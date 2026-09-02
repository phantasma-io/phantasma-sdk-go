package carbon

// GovernanceContractMethod identifies a method in the Carbon governance module.
type GovernanceContractMethod uint32

// Governance module method ids the SDK recognises.
const (
	// GovernanceMethodRegisterName registers a name for an address.
	GovernanceMethodRegisterName GovernanceContractMethod = 1
	// GovernanceMethodSetGasConfig replaces the chain's gas configuration.
	GovernanceMethodSetGasConfig GovernanceContractMethod = 3
)

// RegisterNameArgs are governance-module arguments for registering a name: the address the name
// is registered for, then the name.
type RegisterNameArgs struct {
	Address Bytes32
	Name    SmallString
}

// WriteCarbon writes the register-name arguments to w.
func (a *RegisterNameArgs) WriteCarbon(w *Writer) {
	w.Write32(a.Address)
	a.Name.WriteCarbon(w)
}

// ReadCarbon reads the register-name arguments from r.
func (a *RegisterNameArgs) ReadCarbon(r *Reader) {
	a.Address = r.Read32()
	a.Name.ReadCarbon(r)
}
