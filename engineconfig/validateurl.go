package engineconfig

import (
	"github.com/winezer0/processkit/proxy"
)

// validateURL delegates proxy URL validation to the shared proxy contract.
func validateURL(value string) error {
	return proxy.ValidateURL(value)
}
