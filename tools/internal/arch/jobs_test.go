package arch

import (
	"strconv"
	"strings"
	"testing"
)

// Paths of the jobs of the fixture.
const (
	platformJob      = "backend/internal/platform/job"
	platformPostgres = "backend/internal/platform/postgres"
	bookingJobs      = "backend/cmd/booking/jobs.go"
	bookingUnit      = "infra/live/_units/contexts/booking.hcl"
	bookingJobsFile  = "infra/live/_units/contexts/booking.jobs.json"
	catalogUnit      = "infra/live/_units/contexts/catalog.hcl"
)

// jobPlatform is the package platform/job of the fixture: the ways, the
// invocation, and the list of jobs of a command.
const jobPlatform = `package job

// Way is how a job runs.
type Way string

// The ways of a job.
const (
	Queue Way = "queue"
	Task  Way = "task"
)

// Invocation is one run of a job.
type Invocation struct{ Fact string }

// Job is a job of a command, with its handler.
type Job[D any] struct {
	Name string
	Way  Way
	New  func(D) error
}

// List is the list of the jobs of a command.
type List[D any] []Job[D]
`

// postgresPlatform is the package platform/postgres of the fixture, with the
// functions that take the lock of a job.
var postgresPlatform = `package postgres

import (
	"context"

	"` + imp(platformJob) + `"
)

// RunJob runs fn under the lock of the job of inv.
func RunJob(ctx context.Context, inv job.Invocation, fn func() error) error { return fn() }

// HoldJobLock runs fn under the lock of the job name.
func HoldJobLock(ctx context.Context, name string, fn func() error) (bool, error) { return true, fn() }
`

// commandJobs returns the list of jobs of the command of booking, with the
// given elements, the first on line jobLine.
func commandJobs(elements string) string {
	return `package main

import "` + imp(platformJob) + `"

// jobs are the jobs of booking.
var jobs = job.List[struct{}]{
` + elements + `}

var _ = jobs
`
}

// jobLine is the line of the first job of the list of the command.
const jobLine = 7

// jobAt returns the place of a job of the list of the command.
func jobAt(offset int) string {
	return bookingJobs + ":" + strconv.Itoa(jobLine+offset)
}

// expireHolds is the one job of the fixture, in the list of the command.
const expireHolds = "\t{Name: \"expire-holds\", Way: job.Queue},\n"

// unitOf returns the unit of a context, whose inputs hold the given lines,
// the first on line 7.
func unitOf(context, inputs string) string {
	return "# The unit of " + context + ".\nlocals {\n  name = \"" + context + "\"\n}\n\ninputs = {\n" + inputs + "}\n"
}

// readsJobs is the line with which a unit reads the file of its jobs.
const readsJobs = "  jobs = jsondecode(file(\"${get_repo_root()}/infra/live/_units/contexts/${local.name}.jobs.json\")).jobs\n"

// jobsFile is the file of the jobs of booking, with expire-holds on line 3.
const jobsFile = "{\n" +
	"  \"jobs\": {\n" +
	"    \"expire-holds\": {\n" +
	"      \"schedule\": \"rate(5 minutes)\",\n" +
	"      \"way\": \"queue\"\n" +
	"    }\n" +
	"  }\n" +
	"}\n"

// withJobs adds the platform of jobs, the job expire-holds to the command of
// booking and to the file of its jobs, and the unit of booking that reads the
// file.
func withJobs() change {
	return all(
		put(platformJob+"/job.go", jobPlatform),
		put(bookingJobs, commandJobs(expireHolds)),
		put(bookingUnit, unitOf("booking", readsJobs)),
		put(bookingJobsFile, jobsFile),
	)
}

// bookingMode is the file of the mode job of the command of booking.
const bookingMode = "backend/cmd/booking/mode.go"

// runsTasks is the mode job of the command of booking, which runs the jobs
// of the way task through RunTask of platform/job.
var runsTasks = "package main\n\nimport \"" + imp(platformJob) + "\"\n\n" +
	"func runJob(name string) error { return job.RunTask(name) }\n\nvar _ = runJob\n"

// withTasks makes expire-holds a job of the way task, in the command and in
// the file of the jobs, and gives the command the file of its mode, mode,
// unless it is empty.
func withTasks(mode string) change {
	changes := []change{
		withJobs(),
		put(bookingJobs, commandJobs("\t{Name: \"expire-holds\", Way: job.Task},\n")),
		edit(bookingJobsFile, "\"queue\"", "\"task\""),
	}
	if mode != "" {
		changes = append(changes, put(bookingMode, mode))
	}
	return all(changes...)
}

// expiries returns a use case of booking that takes the invocation of a job,
// whose method Expire has the given body, on line expireLine.
func expiries(body string) string {
	return `package app

import (
	"context"

	"` + imp(bookingDomain+"/actor") + `"
	"` + imp(platformJob) + `"
	"` + imp(platformPostgres) + `"
)

// Jobs runs the work of a job under its lock.
type Jobs interface {
	RunJob(ctx context.Context, inv job.Invocation, fn func(Stores) error) (bool, error)
}

// Expiries expires the holds that ran out.
type Expiries struct {
	jobs Jobs
}

// ExpireInput is what Expiries.Expire needs.
type ExpireInput struct {
	Actor      actor.Actor
	Invocation job.Invocation
}

// Expire expires the holds that ran out.
func (e *Expiries) Expire(ctx context.Context, in ExpireInput) error {
` + body + `}

var _ = postgres.RunJob
`
}

// expireLine is the line of the name of Expire in expiries.go.
const expireLine = 28

// withExpiries adds the use case Expire, with the port of the transactions
// of booking, wired in module.go.
func withExpiries(body string) change {
	return all(
		put(platformJob+"/job.go", jobPlatform),
		put(platformPostgres+"/job.go", postgresPlatform),
		put(bookingApp+"/tx.go", bookingTx),
		put(bookingApp+"/expiries.go", expiries(body)),
		wired("booking", "(*app.Expiries).Expire"),
	)
}

func TestCheckJobs(t *testing.T) {
	expire := bookingApp + "/expiries.go:" + strconv.Itoa(expireLine)
	runCases(t, []testCase{
		// arch/job-list
		{
			name:   "job-list passes on a job that the command lists and the unit schedules",
			change: withJobs(),
		},
		{
			name:   "job-list passes on a unit without jobs and a command without a list",
			change: put(catalogUnit, unitOf("catalog", "  name = local.name\n")),
		},
		{
			name: "job-list fires on a job that the unit schedules and the command does not list",
			change: all(withJobs(), edit(bookingJobsFile, "      \"way\": \"queue\"\n    }\n",
				"      \"way\": \"queue\"\n    },\n    \"close-the-day\": {\n      \"schedule\": \"cron(0 3 * * ? *)\",\n      \"way\": \"queue\"\n    }\n")),
			want: []string{bookingJobsFile + ":7: [arch/job-list]"},
		},
		{
			name:   "job-list fires on a job that the command lists and the unit does not schedule",
			change: all(withJobs(), put(bookingJobs, commandJobs(expireHolds+"\t{\"close-the-day\", job.Queue, nil},\n"))),
			want:   []string{jobAt(1) + ": [arch/job-list]"},
		},
		{
			name:   "job-list fires on a job that the command lists twice",
			change: all(withJobs(), put(bookingJobs, commandJobs(expireHolds+expireHolds))),
			want:   []string{jobAt(1) + ": [arch/job-list]"},
		},
		{
			name: "job-list fires on a job whose ways differ",
			change: all(withJobs(), put(bookingJobs, commandJobs("\t{Name: \"expire-holds\", Way: job.Task},\n")),
				put(bookingMode, runsTasks)),
			want: []string{jobAt(0) + ": [arch/job-list]"},
		},
		{
			name:   "job-list fires on a job whose ways differ, the other way round",
			change: all(withJobs(), edit(bookingJobsFile, "\"queue\"", "\"task\"")),
			want:   []string{jobAt(0) + ": [arch/job-list]"},
		},
		{
			name: "job-list fires on a job of the command that it cannot read",
			change: all(withJobs(), put(bookingJobs, commandJobs(
				"\t{Name: name, Way: job.Queue},\n\t{Name: \"expire-holds\", Way: way},\n\tother,\n")),
				put("backend/cmd/booking/names.go", "package main\n\nimport \""+imp(platformJob)+"\"\n\n"+
					"const name = \"expire-holds\"\n\nconst way = job.Queue\n\nvar other = job.Job[struct{}]{}\n")),
			want: []string{
				jobAt(0) + ": [arch/job-list]",
				jobAt(1) + ": [arch/job-list]",
				jobAt(2) + ": [arch/job-list]",
				bookingJobsFile + ":3: [arch/job-list]",
			},
		},
		{
			name:   "job-list fires on a unit that does not read the file of its jobs",
			change: all(withJobs(), put(bookingUnit, unitOf("booking", "  name = local.name\n"))),
			want:   []string{bookingUnit + ":1: [arch/job-list]"},
		},
		{
			name: "job-list fires on a unit that sets its jobs in another way, or reads the jobs of another context",
			change: all(withJobs(), put(bookingUnit, unitOf("booking", "  jobs = {}\n")),
				put(catalogUnit, unitOf("catalog", "  jobs = jsondecode(file(\"${get_repo_root()}/infra/live/_units/contexts/booking.jobs.json\")).jobs\n"))),
			want: []string{
				bookingUnit + ":7: [arch/job-list]",
				catalogUnit + ":7: [arch/job-list]",
			},
		},
		{
			name: "job-list fires on a file of jobs without its unit",
			change: all(withJobs(), remove(bookingUnit),
				put(catalogUnit, unitOf("catalog", "  name = local.name\n"))),
			want: []string{bookingJobsFile + ":1: [arch/job-list]"},
		},
		{
			name: "job-list fires on a file of jobs that it cannot read, and on a job without a way",
			change: all(withJobs(), put(bookingJobsFile, "{\n  \"jobs\": {\n    \"expire-holds\": {\n      \"schedule\": \"rate(5 minutes)\"\n    }\n  }\n}\n"),
				put("infra/live/_units/contexts/catalog.jobs.json", "{\n  \"jobs\": {\n    \"count\": {,\n  }\n}\n"),
				put(catalogUnit, unitOf("catalog", readsJobs))),
			want: []string{
				jobAt(0) + ": [arch/job-list]",
				bookingJobsFile + ":3: [arch/job-list]",
				"infra/live/_units/contexts/catalog.jobs.json:3: [arch/job-list]",
			},
		},

		// arch/job-lock
		{
			name:   "job-lock passes on a job of the way task that the mode of the command runs through RunTask",
			change: withTasks(runsTasks),
		},
		{
			name:   "job-lock fires on a job of the way task that no mode of the command runs through RunTask",
			change: withTasks(""),
			want:   []string{jobAt(0) + ": [arch/job-lock]"},
		},
		{
			name: "job-lock fires on a command that calls a RunTask of its own",
			change: withTasks("package main\n\nfunc RunTask() error { return nil }\n\n" +
				"func runJob() error { return RunTask() }\n\nvar _ = runJob\n"),
			want: []string{jobAt(0) + ": [arch/job-lock]"},
		},
		{
			name:   "job-lock passes on a command whose jobs all run through the queue",
			change: all(withJobs(), put(bookingMode, "package main\n")),
		},
		{
			name: "job-lock passes on a use case that runs its work through RunJob of its port",
			change: withExpiries("\t_, err := e.jobs.RunJob(ctx, in.Invocation, func(st Stores) error {\n" +
				"\t\treturn nil\n\t})\n\treturn err\n"),
		},
		{
			name: "job-lock passes on a use case that takes the lock with platform/postgres",
			change: withExpiries("\tif _, err := postgres.HoldJobLock(ctx, \"expire-holds\", func() error { return nil }); err != nil {\n" +
				"\t\treturn err\n\t}\n\treturn postgres.RunJob(ctx, in.Invocation, func() error { return nil })\n"),
		},
		{
			name:   "job-lock fires on a use case that takes an invocation and no lock",
			change: withExpiries("\t_ = in.Invocation\n\treturn nil\n"),
			want:   []string{expire + ": [arch/job-lock]"},
		},
		{
			name: "job-lock fires on a use case that calls RunJob of something that is no port",
			change: withExpiries("\tvar other interface {\n\t\tRunJob(context.Context, job.Invocation) error\n\t}\n" +
				"\tif other == nil {\n\t\treturn nil\n\t}\n\treturn other.RunJob(ctx, in.Invocation)\n"),
			want: []string{expire + ": [arch/job-lock]"},
		},
	})
}

// TestJobMessages pins the text of a finding of each rule of the jobs, as
// TestMessages does for the other rules.
func TestJobMessages(t *testing.T) {
	dir := newRepo(t)
	all(
		withJobs(),
		edit(bookingJobsFile, "\"expire-holds\"", "\"close-the-day\""),
		withExpiries("\t_ = in.Invocation\n\treturn nil\n"),
	)(t, dir)
	findings, err := Check(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range findings {
		if f.Rule == RuleJobList || f.Rule == RuleJobLock {
			got = append(got, f.String())
		}
	}
	want := []string{
		jobAt(0) + ": [arch/job-list] the command of booking lists the job expire-holds, and " + bookingJobsFile +
			" does not schedule it, so no schedule would ever start it. Fix: add the job, with its schedule and its way, " +
			"to " + bookingJobsFile + ", which the unit of booking reads, or take it out of the list. See TPL-0036.",
		bookingJobsFile + ":3: [arch/job-list] the unit of booking schedules the job close-the-day, and the list of " +
			"jobs of backend/cmd/booking does not name it, so the consumer would send each of its invocations to the " +
			"dead-letter queue. Fix: add the job, with its handler, to the list of jobs of the command, or take it out " +
			"of " + bookingJobsFile + ". See TPL-0036.",
		bookingApp + "/expiries.go:" + strconv.Itoa(expireLine) + ": [arch/job-lock] Expiries.Expire takes the " +
			"invocation of a job in ExpireInput.Invocation, and does not run its work through the lock of the job: no " +
			"call of RunJob of its port of transactions in its body. Fix: do the work of the job inside the function " +
			"that the use case hands to RunJob of its transactions, which records the fact of the invocation and takes " +
			"the lock of the job (platform/postgres.RunJob), so that two runs of the job never overlap and an " +
			"invocation that comes again does nothing; the use case of a job of the way task runs under the lock that " +
			"job.RunTask holds, and takes the time of the run, not the invocation. See TPL-0036.",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestTaskModeMessage pins the text of the finding on a job of the way task
// that no mode runs.
func TestTaskModeMessage(t *testing.T) {
	dir := newRepo(t)
	withTasks("")(t, dir)
	findings, err := Check(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range findings {
		if f.Rule == RuleJobList || f.Rule == RuleJobLock {
			got = append(got, f.String())
		}
	}
	want := jobAt(0) + ": [arch/job-lock] the command of booking lists the job expire-holds of the way task, and calls " +
		"no RunTask of platform/job: no mode runs the job under its lock. Fix: add the mode job to the command, a Mode " +
		"with Arg whose function hands the handlers of the way task and postgres.JobLock to job.RunTask, which holds " +
		"the lock of the job for the whole run (docs/guides/add-a-job.md). See TPL-0036."
	if strings.Join(got, "\n") != want {
		t.Errorf("findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), want)
	}
}
