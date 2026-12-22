package arch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// The rules on jobs (TPL-0036): the scheduled work of a context, which a
// schedule of EventBridge Scheduler starts.
//
// job-list: the jobs of a context are named in two places, which must agree.
// The command of the context, backend/cmd/<context>/, lists them with their
// handlers, in a composite literal of the type job.List of platform/job:
// the consumer runs a job that the list names, and sends the invocation of
// any other job to the dead-letter queue. The file
// infra/live/_units/contexts/<context>.jobs.json gives each job its schedule
// and its way, and the unit of the context, <context>.hcl beside it, reads
// that file as its input jobs, in the one form that jobsInput matches, and
// sets jobs in no other way (checkUnits): so the file is what the unit schedules, and the
// local system reads the same file. A job of one place that the other lacks,
// or a way on which the two disagree, is a finding: a job without its
// schedule never runs, and a schedule without its job fills the dead-letter
// queue. The rule reads the names and the ways of the list as the literal
// writes them, as string literals, or as the constants of platform/job; a
// list that names a job in another way is a finding too, as the rule cannot
// read it.
//
// job-lock: every job runs under the lock of the job. A job of the way
// queue takes it in its use case: a use case of the package app of a
// context whose input carries the invocation of a job, a field of the type
// job.Invocation, runs its work through the function that takes the lock of
// the job: the method RunJob of its port of transactions, or RunJob or
// HoldJobLock of platform/postgres in a context without a domain layer. A
// job of the way task runs under the lock that the mode job of its command
// holds, through RunTask of platform/job: a command whose list of jobs names
// a job of the way task calls RunTask. The use case of such a job takes no
// invocation, and needs no lock of its own; one that called RunJob would
// find the lock taken by its own run, which RunTask reports as a failure.
// The rule sees the body of the use case itself, not a helper that it
// calls, and a call of RunTask anywhere in the command, not what the call
// hands it. A handler of a job that does its work without handing the
// invocation to a use case is not seen either: review holds that.

// Rule identifiers of the jobs.
const (
	RuleJobList = "arch/job-list"
	RuleJobLock = "arch/job-lock"
)

// seeJobs is the decision record of jobs.
const seeJobs = "TPL-0036"

// unitsDir holds the units of the contexts, and the files of their jobs.
const unitsDir = "infra/live/_units/contexts"

// jobsSuffix ends the name of the file of the jobs of a context.
const jobsSuffix = ".jobs.json"

// jobPackage is the package of the platform that defines the jobs.
var jobPackage = path.Join(contextsDir, platformName, "job")

// postgresPackage is the package of the platform that holds the
// transactions, and the locks of the jobs.
var postgresPackage = path.Join(contextsDir, platformName, "postgres")

// The types of platform/job that the rules know.
var (
	invocationType = typeName{jobPackage, "Invocation"}
	jobListType    = typeName{jobPackage, "List"}
	jobWayType     = "Way"
)

// lockCalls are the functions of platform/postgres that take the lock of a
// job, and lockMethod the method of a port of transactions that does.
var (
	lockCalls  = []string{"RunJob", "HoldJobLock"}
	lockMethod = "RunJob"
)

// taskWay is the way of a job that runs as a task of its own, and taskCall
// the function of platform/job with which the mode job of a command runs
// such a job under its lock.
const (
	taskWay  = "task"
	taskCall = "RunTask"
)

// jobsInput is the one line in which a unit sets its input jobs: it reads
// the file of the jobs of its context, which the name of the context names.
var jobsInput = regexp.MustCompile(`^\s*jobs\s*=\s*jsondecode\(file\("\$\{get_repo_root\(\)\}/` +
	regexp.QuoteMeta(unitsDir) + `/(\$\{local\.name\}|[a-z0-9-]+)` + regexp.QuoteMeta(jobsSuffix) + `"\)\)\.jobs\s*$`)

// anyJobsInput is a line of a unit that sets its input jobs in any form.
var anyJobsInput = regexp.MustCompile(`^\s*jobs\s*=`)

// unitName is the line of a unit that names its context.
var unitName = regexp.MustCompile(`^\s*name\s*=\s*"([a-z0-9-]+)"\s*$`)

// listedJob is a job as one of the two places names it.
type listedJob struct {
	name, way string
	path      string
	line      int
}

// checkJobs applies the rules job-list and job-lock.
func (c *checker) checkJobs(d *declarations) error {
	if err := c.checkJobLists(d); err != nil {
		return err
	}
	c.checkJobLocks(d)
	return nil
}

// checkJobLists applies the rule job-list to each context that has a file
// of jobs or a command with a list of jobs.
func (c *checker) checkJobLists(d *declarations) error {
	ways := c.jobWays()
	listed := map[string][]listedJob{}
	runsTasks := map[string]bool{}
	for _, p := range c.module.packages {
		if p.loc.area != areaCmd {
			continue
		}
		for _, f := range p.files {
			if !f.test {
				listed[p.loc.context] = append(listed[p.loc.context], c.commandJobs(d, p, f, ways)...)
				runsTasks[p.loc.context] = runsTasks[p.loc.context] || callsRunTask(d, f)
			}
		}
	}
	for context, jobs := range listed {
		c.checkTaskMode(context, jobs, runsTasks[context])
	}
	files, err := fs.Glob(c.fsys, unitsDir+"/*"+jobsSuffix)
	if err != nil {
		return err
	}
	scheduled := map[string][]listedJob{}
	for _, file := range files {
		context := strings.TrimSuffix(path.Base(file), jobsSuffix)
		jobs, err := c.unitJobs(file)
		if err != nil {
			return err
		}
		scheduled[context] = jobs
	}
	if err := c.checkUnits(files); err != nil {
		return err
	}
	contexts := slices.Sorted(func(yield func(string) bool) {
		for k := range listed {
			if !yield(k) {
				return
			}
		}
		for k := range scheduled {
			if _, ok := listed[k]; !ok && !yield(k) {
				return
			}
		}
	})
	for _, context := range contexts {
		c.compareJobs(context, listed[context], scheduled[context])
	}
	return nil
}

// compareJobs reports each job that one place names and the other does not,
// and each job whose ways differ.
func (c *checker) compareJobs(context string, listed, scheduled []listedJob) {
	file := path.Join(unitsDir, context+jobsSuffix)
	command := path.Join(backendDir, "cmd", context)
	byName := map[string]listedJob{}
	for _, j := range scheduled {
		byName[j.name] = j
	}
	seen := map[string]bool{}
	for _, j := range listed {
		if seen[j.name] {
			c.addJobList(j.path, j.line, "the list of jobs of "+command+" names the job "+j.name+" twice",
				"name each job once, with its handler")
			continue
		}
		seen[j.name] = true
		s, ok := byName[j.name]
		switch {
		case !ok:
			c.addJobList(j.path, j.line, "the command of "+context+" lists the job "+j.name+", and "+file+
				" does not schedule it, so no schedule would ever start it",
				"add the job, with its schedule and its way, to "+file+", which the unit of "+context+
					" reads, or take it out of the list")
		case s.way != j.way:
			c.addJobList(j.path, j.line, "the job "+j.name+" has the way "+strconv.Quote(j.way)+" in the list of jobs of "+
				command+", and the way "+strconv.Quote(s.way)+" in "+file,
				"give the job the same way in both, the way of TPL-0036 by which it runs")
		}
	}
	for _, s := range scheduled {
		if !seen[s.name] {
			c.addJobList(s.path, s.line, "the unit of "+context+" schedules the job "+s.name+", and the list of jobs of "+
				command+" does not name it, so the consumer would send each of its invocations to the dead-letter queue",
				"add the job, with its handler, to the list of jobs of the command, or take it out of "+file)
		}
	}
}

// checkTaskMode reports the first job of the way task in the list of jobs of
// the command of a context that runs no job of that way through RunTask of
// platform/job: no mode would run the job under its lock.
func (c *checker) checkTaskMode(context string, jobs []listedJob, runsTasks bool) {
	if runsTasks {
		return
	}
	for _, j := range jobs {
		if j.way != taskWay {
			continue
		}
		c.add(finding.Finding{
			Path: j.path, Line: j.line, Rule: RuleJobLock, See: seeJobs,
			Message: "the command of " + context + " lists the job " + j.name + " of the way task, and calls no " +
				taskCall + " of platform/job: no mode runs the job under its lock",
			Fix: "add the mode job to the command, a Mode with Arg whose function hands the handlers of the way task and " +
				"postgres.JobLock to job.RunTask, which holds the lock of the job for the whole run " +
				"(docs/guides/add-a-job.md)",
		})
		return
	}
}

// callsRunTask reports whether the file f calls RunTask of platform/job.
func callsRunTask(d *declarations, f *goFile) bool {
	calls := false
	ast.Inspect(f.syntax, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || calls {
			return !calls
		}
		sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != taskCall {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); ok {
			if dir, ok := d.imported(f, x.Name); ok && dir == jobPackage {
				calls = true
			}
		}
		return !calls
	})
	return calls
}

// jobWays returns the ways that platform/job declares, by the names of their
// constants, such as "Queue" for "queue".
func (c *checker) jobWays() map[string]string {
	ways := map[string]string{}
	for _, p := range c.module.packages {
		if p.dir != jobPackage {
			continue
		}
		for _, f := range p.files {
			if f.test {
				continue
			}
			for _, decl := range f.syntax.Decls {
				gen, ok := decl.(*ast.GenDecl)
				if !ok || gen.Tok != token.CONST {
					continue
				}
				for _, spec := range gen.Specs {
					v, ok := spec.(*ast.ValueSpec)
					if !ok || len(v.Names) != len(v.Values) {
						continue
					}
					if t, ok := v.Type.(*ast.Ident); !ok || t.Name != jobWayType {
						continue
					}
					for i, name := range v.Names {
						if way, ok := stringLiteral(v.Values[i]); ok {
							ways[name.Name] = way
						}
					}
				}
			}
		}
	}
	return ways
}

// commandJobs returns the jobs that the lists of jobs in the file f of a
// command name, and reports each element that it cannot read.
func (c *checker) commandJobs(d *declarations, p *goPackage, f *goFile, ways map[string]string) []listedJob {
	var jobs []listedJob
	ast.Inspect(f.syntax, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok || lit.Type == nil {
			return true
		}
		if t, ok := d.resolve(p, f, lit.Type); !ok || t != jobListType {
			return true
		}
		for _, elt := range lit.Elts {
			job, ok := c.readJob(d, f, elt, ways)
			if ok {
				jobs = append(jobs, job)
			}
		}
		return false
	})
	return jobs
}

// readJob reads one element of a list of jobs: a composite literal whose
// fields Name and Way, by their keys or as its first two values, are a
// string literal and a constant of platform/job or a string literal.
func (c *checker) readJob(d *declarations, f *goFile, elt ast.Expr, ways map[string]string) (listedJob, bool) {
	job := listedJob{path: f.path, line: c.module.line(elt.Pos())}
	lit, ok := elt.(*ast.CompositeLit)
	if !ok {
		c.addJobList(job.path, job.line, "an element of the list of jobs is no composite literal, so the rule cannot read the job",
			"write each job as a literal, such as {Name: \"remind-organizers\", Way: job.Queue, New: ...}")
		return job, false
	}
	var name, way ast.Expr
	for i, e := range lit.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			if key, ok := kv.Key.(*ast.Ident); ok {
				switch key.Name {
				case "Name":
					name = kv.Value
				case "Way":
					way = kv.Value
				}
			}
			continue
		}
		switch i {
		case 0:
			name = e
		case 1:
			way = e
		}
	}
	job.name, ok = stringLiteral(name)
	if !ok {
		c.addJobList(job.path, job.line, "a job of the list names itself by something other than a string literal, so the rule cannot read it",
			"write the name of the job as a string literal, the name that the file of the jobs of the unit uses")
		return job, false
	}
	job.way, ok = jobWay(d, f, way, ways)
	if !ok {
		c.addJobList(job.path, job.line, "the job "+job.name+" gives its way by something other than a constant of platform/job, so the rule cannot read it",
			"give the way as a constant of platform/job, such as job.Queue")
		return job, false
	}
	return job, true
}

// jobWay returns the way that expr gives: a constant of platform/job, or a
// string literal.
func jobWay(d *declarations, f *goFile, expr ast.Expr, ways map[string]string) (string, bool) {
	if way, ok := stringLiteral(expr); ok {
		return way, true
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	x, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	if dir, ok := d.imported(f, x.Name); !ok || dir != jobPackage {
		return "", false
	}
	way, ok := ways[sel.Sel.Name]
	return way, ok
}

// unitJobs returns the jobs that a file of jobs schedules, each at the line
// of its name, and reports a file that is not an object whose member jobs
// holds an object of jobs, each an object with a way.
func (c *checker) unitJobs(file string) ([]listedJob, error) {
	data, err := fs.ReadFile(c.fsys, file)
	if err != nil {
		return nil, err
	}
	jobs, line, problem := parseJobs(data)
	if problem != "" {
		c.addJobList(file, line, "the file of the jobs cannot be read: "+problem,
			`write an object whose member "jobs" holds each job by its name, as {"remind-organizers": {"schedule": "rate(5 minutes)", "way": "queue"}}`)
		return nil, nil
	}
	for i := range jobs {
		jobs[i].path = file
	}
	return jobs, nil
}

// parseJobs reads a file of jobs. A file that it cannot read is a finding,
// not an error of the check: it returns what is wrong, and the line where
// the file goes wrong.
func parseJobs(data []byte) (jobs []listedJob, line int, problem string) {
	var whole struct {
		Jobs map[string]struct {
			Way string `json:"way"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(data, &whole); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return nil, lineAt(data, syntax.Offset), err.Error()
		}
		return nil, 1, err.Error()
	}
	if whole.Jobs == nil {
		return nil, 1, `it has no object "jobs"`
	}
	lines, err := jobLines(data)
	if err != nil {
		return nil, 1, err.Error()
	}
	for name, j := range whole.Jobs {
		if j.Way == "" {
			return nil, lines[name], fmt.Sprintf("the job %s has no way", name)
		}
		jobs = append(jobs, listedJob{name: name, way: j.Way, line: lines[name]})
	}
	sort.Slice(jobs, func(a, b int) bool { return jobs[a].line < jobs[b].line })
	return jobs, 0, ""
}

// jobLines returns the line of the name of each job of a file of jobs, which
// json.Unmarshal read before.
func jobLines(data []byte) (map[string]int, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	lines := map[string]int{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if key != "jobs" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, err
			}
			continue
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		for dec.More() {
			name, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if s, ok := name.(string); ok {
				lines[s] = lineAt(data, dec.InputOffset())
			}
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, err
			}
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
	}
	return lines, nil
}

// lineAt returns the line of the byte at offset.
func lineAt(data []byte, offset int64) int {
	offset = min(max(offset, 0), int64(len(data)))
	return 1 + bytes.Count(data[:offset], []byte("\n"))
}

// checkUnits reports each unit of a context that sets its input jobs in
// another way than by reading the file of the jobs of its context, or that
// sets them without such a file, or that does not read the file that exists;
// and a file of jobs of a context without a unit.
func (c *checker) checkUnits(files []string) error {
	units, err := fs.Glob(c.fsys, unitsDir+"/*.hcl")
	if err != nil {
		return err
	}
	read := "set jobs in the inputs of the unit as " + `jobs = jsondecode(file("${get_repo_root()}/` + unitsDir +
		`/${local.name}` + jobsSuffix + `")).jobs`
	for _, file := range files {
		unit := strings.TrimSuffix(file, jobsSuffix) + ".hcl"
		if !slices.Contains(units, unit) {
			c.addJobList(file, 1, file+" schedules the jobs of a context that has no unit "+unit,
				"give the jobs to the unit of the context, or take the file away")
		}
	}
	for _, unit := range units {
		context := strings.TrimSuffix(path.Base(unit), ".hcl")
		file := path.Join(unitsDir, context+jobsSuffix)
		exists := slices.Contains(files, file)
		data, err := fs.ReadFile(c.fsys, unit)
		if err != nil {
			return err
		}
		n, sets := 0, false
		for line := range strings.Lines(string(data)) {
			n++
			if !anyJobsInput.MatchString(line) {
				continue
			}
			sets = true
			if !exists {
				c.addJobList(unit, n, "the unit of "+context+" sets its input jobs, and "+file+" does not exist",
					"put the jobs in "+file+", with which lint-arch compares the list of jobs of the command, and "+read)
				continue
			}
			m := jobsInput.FindStringSubmatch(line)
			if m == nil || (m[1] != context && (m[1] != "${local.name}" || !unitNames(data, context))) {
				c.addJobList(unit, n, "the unit of "+context+" sets its input jobs in another way than by reading "+file, read)
			}
		}
		if exists && !sets {
			c.addJobList(unit, 1, "the unit of "+context+" does not read "+file+
				" as its input jobs, so the unit schedules none of the jobs of the file", read)
		}
	}
	return nil
}

// unitNames reports whether a unit gives its context as its local name.
func unitNames(data []byte, context string) bool {
	for line := range strings.Lines(string(data)) {
		if m := unitName.FindStringSubmatch(line); m != nil {
			return m[1] == context
		}
	}
	return false
}

func (c *checker) addJobList(file string, line int, message, fix string) {
	c.add(finding.Finding{Path: file, Line: line, Rule: RuleJobList, Message: message, Fix: fix, See: seeJobs})
}

// checkJobLocks applies the rule job-lock to the use cases of each context.
func (c *checker) checkJobLocks(d *declarations) {
	for _, context := range c.contexts {
		shape := findTxShape(c.module, d, context)
		for _, p := range c.module.packages {
			if p.dir != layerDir(context, layerApp) {
				continue
			}
			for _, f := range p.files {
				if f.test {
					continue
				}
				for _, decl := range f.syntax.Decls {
					if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
						c.checkJobLock(d, shape, p, f, fn)
					}
				}
			}
		}
	}
}

// checkJobLock reports a use case whose input carries the invocation of a
// job, and whose body takes no lock of a job.
func (c *checker) checkJobLock(d *declarations, shape txShape, p *goPackage, f *goFile, fn *ast.FuncDecl) {
	name, ok := useCaseName(fn)
	if !ok {
		return
	}
	params := paramTypes(fn.Type.Params)
	if len(params) != 2 {
		return
	}
	if first, ok := d.resolve(p, f, params[0]); !ok || first != contextType {
		return
	}
	input, ok := d.resolve(p, f, params[1])
	if !ok {
		return
	}
	field, ok := fieldOfType(d, input, invocationType)
	if !ok {
		return
	}
	s := newScope(d, p, f, fn)
	locks := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || locks {
			return !locks
		}
		sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); ok && !s.declares(x.Name) {
			if dir, ok := d.imported(f, x.Name); ok && dir == postgresPackage && slices.Contains(lockCalls, sel.Sel.Name) {
				locks = true
				return false
			}
		}
		if sel.Sel.Name == lockMethod {
			if t, ok := s.typeOf(sel.X); ok && shape.ports[t] {
				locks = true
				return false
			}
		}
		return true
	})
	if locks {
		return
	}
	c.add(finding.Finding{
		Path: f.path, Line: c.module.line(fn.Name.Pos()), Rule: RuleJobLock, See: seeJobs,
		Message: name + " takes the invocation of a job in " + input.name + "." + field +
			", and does not run its work through the lock of the job: no call of RunJob of its port of transactions " +
			"in its body",
		Fix: "do the work of the job inside the function that the use case hands to RunJob of its transactions, which " +
			"records the fact of the invocation and takes the lock of the job (platform/postgres.RunJob), so that two " +
			"runs of the job never overlap and an invocation that comes again does nothing; the use case of a job of " +
			"the way task runs under the lock that job.RunTask holds, and takes the time of the run, not the invocation",
	})
}

// fieldOfType returns the name of the field of the struct t whose type is
// want.
func fieldOfType(d *declarations, t, want typeName) (string, bool) {
	decl, ok := d.types[t]
	if !ok {
		return "", false
	}
	st, ok := decl.node.Type.(*ast.StructType)
	if !ok {
		return "", false
	}
	for _, field := range st.Fields.List {
		ft, ok := d.resolve(decl.pkg, decl.file, field.Type)
		if !ok || ft != want {
			continue
		}
		if len(field.Names) == 0 {
			return want.name, true
		}
		return field.Names[0].Name, true
	}
	return "", false
}
