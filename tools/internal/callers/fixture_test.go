package callers

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// The paths of the fixtures: the documents of a sample repository with the
// contexts facility, reservation, and notification, as the template has.
const (
	facilityDoc    = "contracts/http/facility.openapi.yaml"
	reservationDoc = "contracts/http/reservation.openapi.yaml"
	// The server of each API, and the client of Facility in Reservation.
	facilityServer    = "backend/internal/facility/internal/adapter/http/oapi-codegen.yaml"
	reservationServer = "backend/internal/reservation/internal/adapter/http/oapi-codegen.yaml"
	facilityClient    = "backend/internal/reservation/internal/adapter/facility/oapi-codegen.yaml"
	// The lists of the operations of the frontend.
	facilityOperations    = "frontend/src/lib/api/facility.operations.yaml"
	reservationOperations = "frontend/src/lib/api/reservation.operations.yaml"
	// The lists that Generate writes: the callers of each API, and the APIs
	// of each caller.
	facilityList     = "backend/internal/facility/internal/adapter/http/callers.gen.go"
	reservationList  = "backend/internal/reservation/internal/adapter/http/callers.gen.go"
	facilityAPIs     = "infra/callers/facility.gen.json"
	notificationAPIs = "infra/callers/notification.gen.json"
	reservationAPIs  = "infra/callers/reservation.gen.json"
	webAPIs          = "infra/callers/web.gen.json"
	// The modules of the frontend that import the generated types.
	clientsPath = "frontend/src/lib/api/server/clients.ts"
	roomsModule = "frontend/src/features/facility/server/rooms.ts"
)

// document returns an API document whose x-callers, on line 5, is the YAML
// after the key: "\n  - web" for a list of web, its first entry on line 6. An
// empty list leaves the key out. Its operations are those of Facility, and
// one without an operationId.
func document(list string) string {
	doc := "openapi: 3.1.0\ninfo:\n  title: An API\n  version: 0.1.0\nsecurity:\n  - bearer: []\n"
	if list != "" {
		doc = strings.Replace(doc, "security:", "x-callers:"+list+"\nsecurity:", 1)
	}
	return doc + operationsYAML
}

// operationsYAML are the paths of document: registerRoom, listRooms, and
// getRoom, in this order, with the parameters of a path, and an operation
// without an operationId.
const operationsYAML = "paths:\n" +
	"  /rooms:\n" +
	"    parameters: []\n" +
	"    get:\n" +
	"      operationId: listRooms\n" +
	"    post:\n" +
	"      operationId: registerRoom\n" +
	"  /rooms/{roomId}:\n" +
	"    get:\n" +
	"      operationId: getRoom\n" +
	"    delete:\n" +
	"      summary: No operationId.\n"

// clientSettings is the configuration of oapi-codegen of a client, on lines
// 1 to 4, without its list.
const clientSettings = "package: facility\noutput: client.gen.go\ngenerate:\n  client: true\n"

// operationList returns a list of the operations: at the root for a list of
// the frontend, its key on line 1 and its first entry on line 2; or under
// output-options for the client of a context, on line 1, its key on line 2,
// and its first entry on line 3.
func operationList(frontend bool, ids ...string) string {
	if frontend {
		return "include-operation-ids:" + list(ids...) + "\n"
	}
	return "output-options:" + strings.ReplaceAll("\ninclude-operation-ids:"+list(ids...), "\n", "\n  ") + "\n"
}

// list writes the names as the YAML of x-callers, one entry on each line.
func list(names ...string) string {
	var b strings.Builder
	for _, name := range names {
		b.WriteString("\n  - " + name)
	}
	return b.String()
}

// sample is the repository of the template: Facility names web and
// reservation, Reservation names web, Reservation has a client of Facility,
// and the frontend imports the types of both, once through the alias @/ and
// once relative, over two lines.
func sample() map[string]string {
	return map[string]string{
		facilityDoc:       document(list("web", "reservation")),
		reservationDoc:    document(list("web")),
		facilityServer:    "package: http\noutput: api.gen.go\n",
		reservationServer: "package: http\noutput: api.gen.go\n",
		facilityClient:    clientSettings + operationList(false, "getRoom"),
		"backend/internal/notification/module.go":        "package notification\n",
		"backend/internal/platform/apitoken/apitoken.go": "package apitoken\n",
		clientsPath: strings.Join([]string{
			`import "server-only";`,
			``,
			`// A context adds its client here, as in:`,
			`//   import type { paths as OrderingPaths } from "../ordering.gen";`,
			`import type { paths as FacilityPaths } from "../facility.gen";`,
			`import type {`,
			`  paths as ReservationPaths,`,
			`} from "../reservation.gen";`,
			``,
		}, "\n"),
		roomsModule:                            "import type { components } from \"@/lib/api/facility.gen\";\n",
		facilityOperations:                     operationList(true, "registerRoom", "listRooms", "getRoom"),
		reservationOperations:                  operationList(true, "listRooms"),
		"frontend/src/lib/api/facility.gen.ts": "export interface paths {}\n",
		"frontend/src/lib/api/billing.gen.ts":  "import type { x } from \"./ordering.gen\";\n",
	}
}

// with returns a copy of files with the changes: a file for each path, and no
// file for an empty text.
func with(files map[string]string, changes map[string]string) map[string]string {
	out := map[string]string{}
	for name, content := range files {
		out[name] = content
	}
	for name, content := range changes {
		if content == "" {
			delete(out, name)
			continue
		}
		out[name] = content
	}
	return out
}

// repository returns a file system with the given files.
func repository(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, content := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return fsys
}

// checkout writes files into a new directory and opens it.
func checkout(t *testing.T, files map[string]string) *os.Root {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

// places writes each finding as "path:line: [rule]".
func places(findings []finding.Finding) []string {
	finding.Sort(findings)
	out := make([]string, 0, len(findings))
	for _, f := range findings {
		out = append(out, fmt.Sprintf("%s:%d: [%s]", f.Path, f.Line, f.Rule))
	}
	return out
}
