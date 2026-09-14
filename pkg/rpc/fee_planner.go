package rpc

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/carbon"
	resp "github.com/phantasma-io/phantasma-sdk-go/pkg/rpc/response"
)

// GasConfigSource is where a planner reads the chain's gas config from. A PhantasmaRPC is one, and
// so is anything shaped like one.
type GasConfigSource interface {
	GetGasConfig(ctx context.Context) (resp.GasConfigResult, error)
}

// InfusionSource reads what an NFT holds at its own address, for planning its burn. A
// GasConfigSource that does not implement it can still plan every message but a burn, for which the
// caller must then state carbon.FeePlanOptions.Infusions.
type InfusionSource interface {
	InfusedAssets(ctx context.Context, tokenID, instanceID uint64) ([]carbon.InfusedAsset, error)
}

// FeePlannerOptions configure a FeePlanner.
type FeePlannerOptions struct {
	// ConfigTTL is how long a fetched gas config is reused before it is read again. Prices change
	// only by governance resolution, but a stale price under-offers every transaction until it is
	// noticed, so the default is short: 60 seconds.
	ConfigTTL time.Duration
}

// PlanRequestOptions are the options of FeePlanner.Plan.
type PlanRequestOptions struct {
	carbon.FeePlanOptions
	// RefreshConfig reads the gas config again before planning, ignoring the cache.
	RefreshConfig bool
}

// ChainFeeParams are chain parameters the fee flow needs that are not part of the on-chain
// carbon.GasConfig: they describe the node's admission rules rather than its prices, and arrive in
// the same getGasConfig answer.
type ChainFeeParams struct {
	// ExpiryWindow is the longest lifetime the chain admits for a transaction. The chain refuses an
	// expiry at or beyond now + ExpiryWindow. Feed it to carbon.ExpiryWithin when a person sits
	// between building a transaction and signing it.
	ExpiryWindow time.Duration
	// BlockRateTarget is the target time between blocks.
	BlockRateTarget time.Duration
	// GasModelVersion is the gas model the node runs: 1 = the original fee model, 2 = gas model v2.
	GasModelVersion uint32
}

// FeePlanner plans transaction fees against one chain: reads that chain's gas config from its RPC
// client, keeps it for a short while, and prices messages with it. A PhantasmaRPC owns one as
// Fees(), so a process talking to several chains has one planner per chain and no shared state.
// Safe for concurrent use.
type FeePlanner struct {
	source GasConfigSource
	ttl    time.Duration
	now    func() time.Time

	mu     sync.Mutex
	cached *cachedGasConfig
}

type cachedGasConfig struct {
	config    carbon.GasConfig
	params    ChainFeeParams
	fetchedAt time.Time
}

// NewFeePlanner creates a planner reading its gas config from source.
func NewFeePlanner(source GasConfigSource, options FeePlannerOptions) *FeePlanner {
	ttl := options.ConfigTTL
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	return &FeePlanner{source: source, ttl: ttl, now: time.Now}
}

// Config is the chain's gas config, read from the source when the cached one is missing or expired,
// or when refresh is set.
func (p *FeePlanner) Config(ctx context.Context, refresh bool) (carbon.GasConfig, error) {
	cached, err := p.read(ctx, refresh)
	if err != nil {
		return carbon.GasConfig{}, err
	}
	return cached.config, nil
}

// ChainParams are the chain's admission parameters, from the same answer and the same cache as Config.
func (p *FeePlanner) ChainParams(ctx context.Context, refresh bool) (ChainFeeParams, error) {
	cached, err := p.read(ctx, refresh)
	if err != nil {
		return ChainFeeParams{}, err
	}
	return cached.params, nil
}

// Invalidate forgets the cached config; the next plan reads it again.
func (p *FeePlanner) Invalidate() {
	p.mu.Lock()
	p.cached = nil
	p.mu.Unlock()
}

// Plan plans a message against the chain's current prices. See carbon.PlanFees.
func (p *FeePlanner) Plan(ctx context.Context, msg carbon.TxMsg, options PlanRequestOptions) (carbon.FeePlan, error) {
	config, err := p.Config(ctx, options.RefreshConfig)
	if err != nil {
		return carbon.FeePlan{}, err
	}
	planOptions, err := p.withInfusions(ctx, msg, options.FeePlanOptions)
	if err != nil {
		return carbon.FeePlan{}, err
	}
	return carbon.PlanFees(msg, &config, planOptions)
}

// PlanWith plans a message against a config the caller already holds. It touches no network and no
// cache.
func (p *FeePlanner) PlanWith(config *carbon.GasConfig, msg carbon.TxMsg, options carbon.FeePlanOptions) (carbon.FeePlan, error) {
	return carbon.PlanFees(msg, config, options)
}

// withInfusions fills in what the burned NFTs hold. A burn returns whatever the NFT's own address
// holds, and the chain charges for each returned asset. That set is chain state the message does
// not carry, and it has no costlier bound, so the pure planner demands it. Here there is a chain to
// ask, so it is read unless the caller stated it. An empty list states that the NFTs hold nothing.
//
// A message may burn several instances. A wallet burning a selection sends a CallMulti of burns.
// Each instance is read at its own address, because the fee follows every returned asset separately.
func (p *FeePlanner) withInfusions(ctx context.Context, msg carbon.TxMsg, options carbon.FeePlanOptions) (carbon.FeePlanOptions, error) {
	if options.Infusions != nil {
		return options, nil
	}
	burned := carbon.BurnedInstances(msg)
	if len(burned) == 0 {
		return options, nil
	}
	source, ok := p.source.(InfusionSource)
	if !ok {
		return options, fmt.Errorf("this planner's source cannot read what a burned NFT holds: set Infusions (empty when it holds nothing) or plan through a PhantasmaRPC")
	}
	infusions := []carbon.InfusedAsset{}
	for _, instance := range burned {
		held, err := source.InfusedAssets(ctx, instance.TokenID, instance.InstanceID)
		if err != nil {
			return options, fmt.Errorf("reading what the burned NFT holds: %w", err)
		}
		infusions = append(infusions, held...)
	}
	options.Infusions = infusions
	return options, nil
}

func (p *FeePlanner) read(ctx context.Context, refresh bool) (*cachedGasConfig, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if !refresh && p.cached != nil && now.Sub(p.cached.fetchedAt) < p.ttl {
		return p.cached, nil
	}
	result, err := p.source.GetGasConfig(ctx)
	if err != nil {
		return nil, err
	}
	config, err := result.ToGasConfig()
	if err != nil {
		return nil, err
	}
	entry := &cachedGasConfig{
		config: config,
		params: ChainFeeParams{
			ExpiryWindow:    time.Duration(result.ExpiryWindow) * time.Millisecond,
			BlockRateTarget: time.Duration(result.BlockRateTarget) * time.Millisecond,
			GasModelVersion: result.GasModelVersion,
		},
		fetchedAt: now,
	}
	p.cached = entry
	return entry, nil
}
