//go:build integration

package job_test

import (
	"encoding/json"
	"io/fs"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/awsconfig/awstest"
)

// The cluster and the family of a job of the way task in these tests, as the
// module monitoring names them in the rule of the failed jobs.
const (
	failedCluster = "arn:aws:ecs:us-east-1:123456789012:cluster/test"
	failedFamily  = "test-reservation-job-close-the-day"
)

// failedJobsPattern returns the pattern of the rule of the failed jobs as
// infra/modules/monitoring writes it: its file job-failed.json, which says
// which stopped tasks failed, with the cluster and the family of the job.
func failedJobsPattern(t *testing.T) string {
	t.Helper()
	data, err := fs.ReadFile(modules, "monitoring/job-failed.json")
	if err != nil {
		t.Fatal(err)
	}
	var detail map[string]any
	if err := json.Unmarshal(data, &detail); err != nil {
		t.Fatal(err)
	}
	detail["clusterArn"] = []string{failedCluster}
	detail["taskDefinitionArn"] = []any{map[string]string{"prefix": "arn:aws:ecs:us-east-1:123456789012:task-definition/" + failedFamily + ":"}}
	pattern, err := json.Marshal(map[string]any{
		"source":      []string{"aws.ecs"},
		"detail-type": []string{"ECS Task State Change"},
		"detail":      detail,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(pattern)
}

// container is a container of a task in a task state change of ECS; a nil
// exit code is one that ECS leaves out, as for a container that never ran.
type container struct {
	name     string
	exitCode *int
}

// exited returns a container that ended with the status.
func exited(name string, code int) container {
	return container{name: name, exitCode: &code}
}

// taskStateChange returns a task state change of ECS, in the form of "Amazon
// ECS task state change events" of the Amazon ECS Developer Guide.
func taskStateChange(t *testing.T, cluster, definition, lastStatus, stopCode string, containers ...container) string {
	t.Helper()
	var list []map[string]any
	for _, c := range containers {
		entry := map[string]any{"name": c.name, "lastStatus": lastStatus}
		if c.exitCode != nil {
			entry["exitCode"] = *c.exitCode
		}
		list = append(list, entry)
	}
	detail := map[string]any{
		"clusterArn":        cluster,
		"taskArn":           "arn:aws:ecs:us-east-1:123456789012:task/test/0123456789abcdef0123456789abcdef",
		"taskDefinitionArn": definition,
		"lastStatus":        lastStatus,
		"desiredStatus":     "STOPPED",
		"containers":        list,
	}
	if stopCode != "" {
		detail["stopCode"] = stopCode
		detail["stoppedReason"] = "Essential container in task exited"
	}
	event, err := json.Marshal(map[string]any{
		"version":     "0",
		"id":          "3317b2af-7005-947d-b652-f55e762e571a",
		"detail-type": "ECS Task State Change",
		"source":      "aws.ecs",
		"account":     "123456789012",
		"time":        "2031-01-15T03:00:05Z",
		"region":      "us-east-1",
		"resources":   []string{"arn:aws:ecs:us-east-1:123456789012:task/test/0123456789abcdef0123456789abcdef"},
		"detail":      detail,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(event)
}

// The rule of the failed jobs, tried on AWS Emulator, which matches an event
// against a pattern as EventBridge does (TestEventPattern): it selects a task
// of a job that stopped with a status other than 0 and one that could not
// start its container, and leaves out a task of the job that ended with 0, a
// task that still runs, and the tasks of another family or another cluster
// (TPL-0036). This is also a test of the emulator (TPL-0017).
func TestTheRuleOfTheFailedJobsSelectsTheTasksThatFailed(t *testing.T) {
	t.Parallel()
	bus := eventbridge.NewFromConfig(awstest.Config(t))
	pattern := failedJobsPattern(t)
	definition := "arn:aws:ecs:us-east-1:123456789012:task-definition/" + failedFamily + ":4"
	tests := []struct {
		name  string
		event string
		want  bool
	}{
		{"a job that failed", taskStateChange(t, failedCluster, definition, "STOPPED", "EssentialContainerExited",
			exited("reservation", 1), exited("collector", 0)), true},
		{"a job whose collector failed", taskStateChange(t, failedCluster, definition, "STOPPED", "EssentialContainerExited",
			exited("reservation", 0), exited("collector", 137)), true},
		{"a job that could not start its container", taskStateChange(t, failedCluster, definition, "STOPPED", "TaskFailedToStart",
			container{name: "reservation"}, container{name: "collector"}), true},
		{"a job that worked", taskStateChange(t, failedCluster, definition, "STOPPED", "EssentialContainerExited",
			exited("reservation", 0), exited("collector", 0)), false},
		{"a job that runs", taskStateChange(t, failedCluster, definition, "RUNNING", "",
			container{name: "reservation"}, container{name: "collector"}), false},
		{"another family whose name starts with that of the job", taskStateChange(t, failedCluster,
			"arn:aws:ecs:us-east-1:123456789012:task-definition/"+failedFamily+"-early:1", "STOPPED", "EssentialContainerExited",
			exited("reservation", 1)), false},
		{"a service of the context", taskStateChange(t, failedCluster,
			"arn:aws:ecs:us-east-1:123456789012:task-definition/test-reservation:7", "STOPPED", "EssentialContainerExited",
			exited("reservation", 1)), false},
		{"a task of another cluster", taskStateChange(t, "arn:aws:ecs:us-east-1:123456789012:cluster/other", definition,
			"STOPPED", "EssentialContainerExited", exited("reservation", 1)), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out, err := bus.TestEventPattern(t.Context(), &eventbridge.TestEventPatternInput{
				EventPattern: aws.String(pattern),
				Event:        aws.String(tt.event),
			})
			if err != nil {
				t.Fatalf("cannot test the pattern on AWS Emulator; run `make aws-server` first: %v", err)
			}
			if out.Result != tt.want {
				t.Errorf("the rule of the failed jobs selects %s: %v, want %v\npattern: %s\nevent: %s", tt.name, out.Result, tt.want, pattern, tt.event)
			}
		})
	}
}
