//go:build !windows

package scanner

type unavailableProvider struct{}

func newPlatformProvider() Provider { return unavailableProvider{} }

func (unavailableProvider) List() ([]Device, error) { return nil, ErrUnavailable }

func (unavailableProvider) Scan(Request, string) (Result, error) {
	return Result{}, ErrUnavailable
}
