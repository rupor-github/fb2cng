package convert

import (
	"context"

	"go.uber.org/zap"

	"fbc/common"
	"fbc/state"
)

// RunBrowser converts exactly one book in an isolated workspace using the
// prepared browser configuration and the usual format adapters.
func RunBrowser(ctx context.Context, src, dst string, format common.OutputFmt, log *zap.Logger) error {
	env := state.EnvFromContext(ctx)
	env.NoDirs = true
	// The output directory is private to this job. Use rename-based publication.
	env.Overwrite = true
	if err := prepareBookAssets(env, format, log); err != nil {
		return err
	}
	return processSingleBook(ctx, src, dst, format, processBookOptions{}, log)
}
