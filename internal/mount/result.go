package mount

const (
	StatusMounted  = "mounted"
	StatusExternal = "external"
)

type Result struct {
	Status     string
	MountPoint string
	Message    string
	CanUnmount bool
}
