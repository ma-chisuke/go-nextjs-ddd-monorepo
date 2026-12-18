package arch

import "testing"

const platformAPIToken = "backend/internal/platform/apitoken"

// apitokenFile declares the caller of a request in a context.
const apitokenFile = "package apitoken\n\nimport \"context\"\n\ntype Caller struct{ ID string }\n\n" +
	"func CallerFrom(ctx context.Context) (Caller, bool) { return Caller{}, false }\n"

// useCase is a file of package app of booking that imports context and the
// actor of the domain, and declares decl on line useCaseLine.
func useCase(decl string) string {
	return "package app\n\nimport (\n\t\"context\"\n\n\t\"" + imp(bookingDomain+"/actor") + "\"\n)\n\n" +
		"var _ actor.Actor\n\n" + decl + "\n"
}

// useCaseLine is the line of the first declaration in a file of useCase.
const useCaseLine = "11"

func TestCheckActorInput(t *testing.T) {
	at := func(file, line string) string { return file + ":" + line + ": [arch/actor-input]" }
	runCases(t, []testCase{
		{
			name:   "actor-input fires on a use case whose input has no field Actor",
			change: edit(bookingApp+"/book.go", "\tActor  actor.Actor\n", ""),
			want:   []string{at(bookingApp+"/book.go", "35")},
		},
		{
			name: "actor-input fires on parameters after the context, on nothing after it, and on an input that is no struct",
			change: all(put(bookingApp+"/more.go", useCase(
				"func (b *Book) Cancel(ctx context.Context, room string, why string) error { return nil }\n\n"+
					"func Ping(ctx context.Context) error { return nil }\n\n"+
					"type Rooms []string\n\n"+
					"func Count(ctx context.Context, rooms Rooms) int { return len(rooms) }\n\n"+
					"func Twice(ctx, again context.Context) error { return nil }")),
				wired("booking", "(*app.Book).Cancel", "app.Ping", "app.Count", "app.Twice")),
			want: []string{
				at(bookingApp+"/more.go", useCaseLine), at(bookingApp+"/more.go", "13"),
				at(bookingApp+"/more.go", "17"), at(bookingApp+"/more.go", "19"),
			},
		},
		{
			name: "actor-input fires on a field Actor of another type",
			change: all(put(bookingApp+"/more.go", useCase(
				"type CancelInput struct {\n\tActor string\n}\n\n"+
					"func (b *Book) Cancel(ctx context.Context, in CancelInput) error { return nil }")),
				wired("booking", "(*app.Book).Cancel")),
			want: []string{at(bookingApp+"/more.go", "15")},
		},
		{
			name: "actor-input passes an input that embeds the actor, a pointer to an input, and what is no use case",
			change: all(
				put(bookingApp+"/more.go", useCase(
					"type Who struct{ Actor actor.Actor }\n\n"+
						"type CancelInput struct {\n\tWho\n\tRoom string\n}\n\n"+
						"func (b *Book) Cancel(ctx context.Context, in *CancelInput) error { return nil }\n\n"+
						"func (b *Book) cancel(ctx context.Context, room string) error { return nil }\n\n"+
						"type helper struct{}\n\n"+
						"func (helper) Help(ctx context.Context, room string) error { return nil }\n\n"+
						"func Parse(s string) (int, error) { return 0, nil }\n\n"+
						"func Wait(n int, ctx context.Context) error { return nil }")),
				put(bookingApp+"/more_test.go", useCase("func Seed(ctx context.Context, room string) error { return nil }")),
				put(bookingApp+"/apptest/fake.go", "package apptest\n\nimport \"context\"\n\n"+
					"type Repo struct{}\n\nfunc (Repo) Save(ctx context.Context, room string) error { return nil }\n"),
				put(bookingHTTP+"/more.go", "package http\n\nimport \"context\"\n\n"+
					"func Serve(ctx context.Context, room string) error { return nil }\n"),
				wired("booking", "(*app.Book).Cancel"),
			),
		},
		{
			name: "actor-input passes the actor of app in a context without a domain layer",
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
				wired("catalog", "(*app.Rooms).Find"),
			),
		},
	})
}

func TestCheckActorContext(t *testing.T) {
	at := func(file, line string) string { return file + ":" + line + ": [arch/actor-context]" }
	withAPIToken := func(changes ...change) change {
		return all(append([]change{put(platformAPIToken+"/apitoken.go", apitokenFile)}, changes...)...)
	}
	runCases(t, []testCase{
		{
			name: "actor-context fires on an import of apitoken in app, in the domain, and under them",
			change: withAPIToken(
				put(bookingApp+"/caller.go", goFileImporting("app", imp(platformAPIToken))),
				put(bookingDomain+"/caller.go", goFileImporting("domain", imp(platformAPIToken))),
				put(bookingApp+"/apptest/caller.go", goFileImporting("apptest", imp(platformAPIToken))),
				put(catalogApp+"/caller.go", goFileImporting("app", imp(platformAPIToken+"/inner"))),
				put(platformAPIToken+"/inner/inner.go", "package inner\n"),
			),
			want: []string{
				at(bookingApp+"/apptest/caller.go", "4"), at(bookingApp+"/caller.go", "4"),
				at(bookingDomain+"/caller.go", "4"), at(catalogApp+"/caller.go", "4"),
			},
		},
		{
			name: "actor-context fires on Value of a context: a parameter, a field, a method value, and an unknown value",
			change: put(bookingApp+"/who.go", useCase(
				"func who(ctx context.Context) any { return ctx.Value(\"who\") }\n\n"+
					"type job struct{ ctx context.Context }\n\n"+
					"func (j job) who() any { get := j.ctx.Value; return get(1) }\n\n"+
					"func whoOf(r interface{ Context() context.Context }) any { return r.Context().Value(1) }\n\n"+
					"type scoped struct{ context.Context }\n\n"+
					"type wrapped interface{ context.Context }\n\n"+
					"func (s scoped) who(w wrapped) (any, any) { return s.Value(1), w.Value(2) }")),
			want: []string{
				at(bookingApp+"/who.go", useCaseLine), at(bookingApp+"/who.go", "15"), at(bookingApp+"/who.go", "17"),
				at(bookingApp+"/who.go", "23"), at(bookingApp+"/who.go", "23"),
			},
		},
		{
			name: "actor-context fires in the domain beside domain-purity, which the import of context breaks",
			change: put(bookingDomain+"/who.go", "package domain\n\nimport \"context\"\n\n"+
				"func who(ctx context.Context) any { return ctx.Value(1) }\n"),
			want: []string{bookingDomain + "/who.go:3: [arch/domain-purity]", at(bookingDomain+"/who.go", "5")},
		},
		{
			name: "actor-context passes the adapters, a test of app, and a Value that is no value of a context",
			change: withAPIToken(
				put(bookingHTTP+"/caller.go", "package http\n\nimport (\n\t\"context\"\n\n\t\""+imp(platformAPIToken)+"\"\n)\n\n"+
					"func who(ctx context.Context) any { c, _ := apitoken.CallerFrom(ctx); _ = ctx.Value(1); return c }\n"),
				put(bookingApp+"/who_test.go", "package app\n\nimport (\n\t\"context\"\n\n\t\""+imp(platformAPIToken)+"\"\n)\n\n"+
					"func who(ctx context.Context) any { c, _ := apitoken.CallerFrom(ctx); _ = ctx.Value(1); return c }\n"),
				put("backend/internal/platform/page/page.go", "package page\n\nfunc Value(n int) int { return n }\n"),
				put(bookingApp+"/who.go", "package app\n\nimport (\n\t\"context\"\n\n\t\""+imp("backend/internal/platform/page")+"\"\n)\n\n"+
					"type setting struct{ Value int }\n\n"+
					"func value(ctx context.Context, s setting, m interface{ Get() interface{ Value(a, b int) int } }) int {\n"+
					"\treturn s.Value + page.Value(1) + m.Get().Value(1, 2) + len(ctx.Err().Error())\n}\n\n"+
					"type keyed struct{ context.Context }\n\n"+
					"func (keyed) Value(key any) any { return key }\n\n"+
					"func (k keyed) get() any { return k.Value(1) }\n"),
			),
		},
	})
}
