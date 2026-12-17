package arch

import "testing"

const (
	platformEvent = "backend/internal/platform/event"
	bookingEvent  = "backend/internal/booking/internal/adapter/event"
)

// envelopeFile declares the envelope of an integration event.
const envelopeFile = "package event\n\ntype Envelope struct {\n\tType string\n\tData []byte\n}\n\n" +
	"type Handler func(Envelope) error\n"

// reader is a file of package app that imports the envelope and declares decl.
func reader(decl string) string {
	return "package app\n\nimport (\n\t\"" + imp(platformEvent) + "\"\n)\n\n" + decl + "\n"
}

// The line of the first declaration in a file of reader.
const readerLine = "7"

func TestCheckEventData(t *testing.T) {
	at := func(file, line string) string { return bookingApp + "/" + file + ":" + line + ": [arch/event-data]" }
	// with adds the envelope and the files of a change to the fixture.
	with := func(changes ...change) change {
		return all(append([]change{put(platformEvent+"/event.go", envelopeFile)}, changes...)...)
	}
	runCases(t, []testCase{
		{
			name: "event-data fires on the data of a parameter, of a pointer, and of a field",
			change: with(put(bookingApp+"/notify.go", reader("func size(e event.Envelope, p *event.Envelope) int { return len(e.Data) + len(p.Data) }\n\n"+
				"type kept struct{ last event.Envelope }\n\nfunc (k kept) size() int { return len(k.last.Data) }"))),
			want: []string{at("notify.go", "11"), at("notify.go", readerLine), at("notify.go", readerLine)},
		},
		{
			name: "event-data fires on an envelope whose type the declarations do not tell",
			change: with(put(bookingApp+"/notify.go", reader("func sizes(events []event.Envelope) (n int) {\n"+
				"\tfor _, e := range events {\n\t\tn += len(e.Data)\n\t}\n\treturn n\n}"))),
			want: []string{at("notify.go", "9")},
		},
		{
			name: "event-data fires in a file that imports no envelope, in a package that does",
			change: with(
				put(bookingApp+"/ports.go", reader("type Mapping interface{ Map() event.Envelope }")),
				put(bookingApp+"/notify.go", "package app\n\nfunc size(m Mapping) int { return len(m.Map().Data) }\n"),
			),
			want: []string{at("notify.go", "3")},
		},
		{
			name: "event-data passes an envelope that app hands on, and its other attributes",
			change: with(put(bookingApp+"/notify.go", reader("type Store interface{ Add(event.Envelope) error }\n\n"+
				"func keep(s Store, e event.Envelope) (string, error) { return e.Type, s.Add(e) }"))),
		},
		{
			name: "event-data passes a field Data of another type, and a name Data of another package",
			change: with(
				put("backend/internal/platform/page/page.go", "package page\n\ntype Data struct{}\n"),
				put(bookingApp+"/notify.go", "package app\n\nimport (\n\t\""+imp(platformEvent)+"\"\n\t\""+
					imp("backend/internal/platform/page")+"\"\n)\n\ntype report struct{ Data []byte }\n\n"+
					"func size(r report, _ event.Envelope, _ page.Data) int { return len(r.Data) }\n"),
			),
		},
		{
			name: "event-data passes the adapter, a test of app, and app without the envelope",
			change: with(
				put(bookingEvent+"/handler.go", "package event\n\nimport platformevent \""+imp(platformEvent)+"\"\n\n"+
					"func size(e platformevent.Envelope) int { return len(e.Data) }\n"),
				put(bookingApp+"/notify_test.go", reader("func size(e event.Envelope) int { return len(e.Data) }")),
				put(catalogApp+"/report.go", "package app\n\nfunc size(r interface{ Page() struct{ Data []byte } }) int { return len(r.Page().Data) }\n"),
			),
		},
	})
}
