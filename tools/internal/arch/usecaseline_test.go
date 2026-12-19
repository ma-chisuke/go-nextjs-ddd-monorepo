package arch

import (
	"path"
	"strings"
	"testing"
)

// wired hands use cases of a case about another rule to the package usecase,
// in a file of the package of module.go of the context, as module.go hands
// the use case of the fixture: each use is a method expression, such as
// (*app.Holds).Hold, or a function of app, such as app.Ping.
func wired(context string, uses ...string) change {
	var b strings.Builder
	b.WriteString("package " + context + "\n\nimport (\n")
	b.WriteString("\t\"" + imp(layerDir(context, layerApp)) + "\"\n")
	b.WriteString("\t\"" + imp(platformUseCase) + "\"\n)\n\n")
	b.WriteString("// Wired holds the use cases of the case.\nvar Wired = []any{\n")
	for _, use := range uses {
		b.WriteString("\tusecase.Read(" + use + "),\n")
	}
	b.WriteString("}\n")
	return put(path.Join(contextsDir, context, "wired.go"), b.String())
}

// bookingModule is the file of module.go of booking.
const bookingModule = "backend/internal/booking/module.go"

// cancelUseCase is a use case of booking, beside Book.Do, that keeps the rule
// actor-input; its name is on line cancelLine.
const cancelUseCase = "package app\n\nimport \"context\"\n\n" +
	"// Cancel cancels a booking.\nfunc (b *Book) Cancel(ctx context.Context, in BookInput) error { return nil }\n"

const cancelLine = "6"

func TestCheckUseCaseLine(t *testing.T) {
	at := func(file, line string) string { return file + ":" + line + ": [arch/use-case-line]" }
	runCases(t, []testCase{
		{
			name:   "use-case-line fires on a use case that module.go does not hand to the package usecase",
			change: put(bookingApp+"/cancel.go", cancelUseCase),
			want:   []string{at(bookingApp+"/cancel.go", cancelLine)},
		},
		{
			name: "use-case-line fires on a use case of a context whose module.go has no line at all",
			change: all(
				put(catalogApp+"/find.go", "package app\n\nimport \"context\"\n\n"+
					"// Actor is who runs a use case.\ntype Actor struct{ ID string }\n\n"+
					"// FindInput is what Rooms.Find needs.\ntype FindInput struct {\n\tActor Actor\n\tName  string\n}\n\n"+
					"// Find finds a room.\nfunc (r *Rooms) Find(ctx context.Context, in FindInput) (Room, error) { return Room{}, nil }\n"),
				edit(catalogGlossary, "| `MaxCapacity` | largest capacity | The most people any room holds. |\n",
					"| `MaxCapacity` | largest capacity | The most people any room holds. |\n"+
						"| `Actor` | actor | Who runs a use case. |\n| `FindInput` | search | What finding a room needs. |\n"),
				edit(catalogJA, "| `MaxCapacity` | 最大の定員 | どの部屋にも入れる人数の上限。 |\n",
					"| `MaxCapacity` | 最大の定員 | どの部屋にも入れる人数の上限。 |\n"+
						"| `Actor` | アクター | ユースケースを実行する者。 |\n| `FindInput` | 検索内容 | 部屋を探すのに要るもの。 |\n"),
			),
			want: []string{at(catalogApp+"/find.go", "15")},
		},
		{
			name: "use-case-line fires on a line that names the use case otherwise, and on what is no use case of app",
			change: all(
				edit(bookingModule, `"Do", book.Do`, `"Book", book.Do`),
				put("backend/internal/booking/more.go", "package booking\n\nimport (\n\t\"context\"\n\n"+
					"\t\""+imp(bookingApp)+"\"\n\t\""+imp(platformUseCase)+"\"\n)\n\n"+
					"// More is a use case that is no method of app.\n"+
					"var More = usecase.Change(nil, \"More\", func(context.Context, app.BookInput) (int, error) { return 0, nil }, nil)\n"),
			),
			want: []string{at(bookingModule, "18"), at("backend/internal/booking/more.go", "11")},
		},
		{
			name: "use-case-line fires on an adapter that calls a use case of app, and on module.go that does",
			change: all(
				put(bookingApp+"/ping.go", "package app\n\nimport \"context\"\n\n"+
					"// Ping is a use case that is a function.\nfunc Ping(ctx context.Context, in BookInput) error { return nil }\n"),
				wired("booking", "app.Ping"),
				put(bookingHTTP+"/direct.go", "package http\n\nimport (\n\t\"context\"\n\n\t\""+imp(bookingApp)+"\"\n)\n\n"+
					"type direct struct{ book *app.Book }\n\n"+
					"func (d direct) serve(ctx context.Context, in app.BookInput) error {\n"+
					"\tif err := app.Ping(ctx, in); err != nil {\n\t\treturn err\n\t}\n"+
					"\tdo := d.book.Do\n\treturn do(ctx, in)\n}\n"),
				edit(bookingModule, "\treturn bookinghttp.NewHandler(", "\t_ = book.Do\n\treturn bookinghttp.NewHandler("),
			),
			want: []string{at(bookingHTTP+"/direct.go", "12"), at(bookingHTTP+"/direct.go", "15"), at(bookingModule, "18")},
		},
		{
			name: "use-case-line passes Read, a function of app, a method expression, the fields of a struct of use cases, and tests",
			change: all(
				put(bookingApp+"/ping.go", "package app\n\nimport \"context\"\n\n"+
					"// Ping is a use case that is a function.\nfunc Ping(ctx context.Context, in BookInput) error { return nil }\n"),
				put(bookingApp+"/cancel.go", cancelUseCase),
				wired("booking", "app.Ping", "(*app.Book).Cancel"),
				put(bookingHTTP+"/ops.go", "package http\n\nimport (\n\t\"context\"\n\n\t\""+imp(bookingApp)+"\"\n)\n\n"+
					"// UseCases are the use cases that the operations call.\ntype UseCases struct {\n"+
					"\tDo     func(context.Context, app.BookInput) error\n\tCancel func(context.Context, app.BookInput) error\n}\n\n"+
					"type ops struct{ book UseCases }\n\n"+
					"func (o ops) serve(ctx context.Context, in app.BookInput) error {\n"+
					"\tif err := o.book.Do(ctx, in); err != nil {\n\t\treturn err\n\t}\n\treturn o.book.Cancel(ctx, in)\n}\n"),
				put(bookingHTTP+"/direct_test.go", "package http\n\nimport (\n\t\"context\"\n\n\t\""+imp(bookingApp)+"\"\n)\n\n"+
					"func serve(ctx context.Context, b *app.Book, in app.BookInput) error { return b.Do(ctx, in) }\n"),
			),
		},
	})
}
