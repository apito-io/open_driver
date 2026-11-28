//go:build cloudflare

package project

import (
	"context"
	"fmt"

	"github.com/apito-io/engine/interfaces"
	"github.com/apito-io/engine/models"
)

// CheckOpenCoreConnection is not available in the Cloudflare build.
func CheckOpenCoreConnection(ctx context.Context, conf *models.Config, cred *models.DriverCredentials) (interfaces.ConnectionCheck, error) {
	return interfaces.ConnectionCheck{}, fmt.Errorf("connection checks are not available in this build")
}
