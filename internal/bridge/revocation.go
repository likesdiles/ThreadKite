package bridge

import (
	"context"
	"time"
)

// A local -reset-devices command may revoke a grant from another process.
// Track only devices that acquired resources outside a control request.
func (a *App) WatchRevocation(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.owners.Range(func(k, v any) bool {
				id := k.(string)
				if !a.Store.Active(id) {
					a.release(id)
				}
				return true
			})
		}
	}
}

func (a *App) release(id string) {
	a.uploads.Revoke(id)
	a.packages.Delete(id)
	if a.Space != nil {
		a.Space.DropPrompts(id)
	}
	for _, project := range a.catalog(true) {
		if project.Space != nil && project.Space != a.Space {
			project.Space.DropPrompts(id)
		}
		a.Preview.CloseOwner(id + ":" + project.ID)
		project.Tools.Close(id)
	}
	a.Preview.CloseOwner(id)
	a.Tools.Close(id)
	a.owners.Delete(id)
}
func (a *App) checkOwner(id string) {
	a.owners.Store(id, true)
	if !a.Store.Active(id) {
		a.release(id)
	}
}
