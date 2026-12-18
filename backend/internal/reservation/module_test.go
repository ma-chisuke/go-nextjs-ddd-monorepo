package reservation

import (
	"log/slog"
	"testing"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitest"
)

// The wiring gives the directory of Facility a timeout that the directory
// accepts: one that leaves a request of the API time to answer when Facility
// does not (TPL-0033). With another, the API would not start.
func TestNewHandlerWiresTheAPI(t *testing.T) {
	t.Parallel()
	handler, err := NewHandler(Deps{
		Logger:         slog.New(slog.DiscardHandler),
		Now:            time.Now,
		FacilityAPIURL: "http://facility:8080",
		PublicKeys:     apitest.PublicKeys(t),
		Signer:         apitest.Signer(t, "reservation"),
	})
	if err != nil || handler == nil {
		t.Fatalf("got the handler %v and the error %v, want a handler", handler, err)
	}
}
