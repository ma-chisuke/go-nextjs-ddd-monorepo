# Terraform and Terragrunt (infra/): formatting, tflint with the AWS ruleset,
# the module READMEs (terraform-docs), and `terraform validate`. Trivy checks
# misconfiguration in make/security.mk. Settings: .tflint.hcl, .terraform-docs.yml.

SETUP_TARGETS += setup-tflint
FMT_TARGETS += fmt-terraform fmt-terragrunt
GEN_TARGETS += gen-terraform-docs
CHECK_TARGETS += fmt-check-terraform fmt-check-terragrunt lint-terraform lint-terraform-docs
CHECK_ALL_TARGETS += validate-terraform

# terraform fmt owns the files of the Terraform language; terragrunt hcl fmt
# owns every other HCL file (terragrunt.hcl, root.hcl, .tflint.hcl).
TF_GLOBS := "*.tf" "*.tfvars" "*.tftest.hcl"
HCL_GLOBS := "*.hcl" ":(exclude)*.tftest.hcl"
# Modules whose README.md terraform-docs maintains.
TF_DOCS_GLOBS := "infra/modules/*.tf" "infra/modules/*README.md"

TFLINT := tflint --config=$(CURDIR)/.tflint.hcl --format=json
TERRAFORM_DOCS := terraform-docs --config=$(CURDIR)/.terraform-docs.yml
TERRAGRUNT_FMT := terragrunt hcl fmt --no-tips --log-custom-format "%msg"

# The directories, among those of the files in scope, that hold a .tf file.
# A test file, tests/*.tftest.hcl, counts for the module that it tests.
tf-dirs = $(FILES) $(1) | xargs -r -n1 dirname | sed "s|/tests$$||" | sort -u | while read -r d; do \
	if [ -n "$$(find "$$d" -maxdepth 1 -name "*.tf" -print -quit)" ]; then echo "$$d"; fi; done

# Installs the tflint plugins that .tflint.hcl pins. Uses the GitHub API without
# a token; set GITHUB_TOKEN only if the rate limit is reached.
setup-tflint:
	tflint --init --config=$(CURDIR)/.tflint.hcl

fmt-terraform:
	@$(FILES) $(TF_GLOBS) | xargs -r terraform fmt -list=false

fmt-terragrunt:
	@$(FILES) $(HCL_GLOBS) | xargs -r -n1 $(TERRAGRUNT_FMT) --log-level error --file

gen-terraform-docs:
	@$(call tf-dirs,$(TF_DOCS_GLOBS)) | xargs -r -n1 $(TERRAFORM_DOCS) > /dev/null

fmt-check-terraform:
	@$(TASK) $@ '$(FILES) $(TF_GLOBS) | xargs -r terraform fmt -check -list=true -no-color \
		| sed "s|$$|:1: [terraform fmt] the file is not formatted. Fix: make fmt|"'

fmt-check-terragrunt:
	@$(TASK) $@ '$(FILES) $(HCL_GLOBS) | { s=0; while read -r f; do $(TERRAGRUNT_FMT) --check --file "$$f" 2>&1 \
		| sed "s|^File .* needs formatting$$|$$f:1: [terragrunt hcl fmt] the file is not formatted. Fix: make fmt|" || s=1; \
		done; exit $$s; }'

# Each module directory in scope, with the modules it calls from the repository.
lint-terraform:
	@$(TASK) $@ '$(call tf-dirs,$(TF_GLOBS)) | { s=0; while read -r d; do \
		$(TFLINT) --chdir="$$d" || s=1; done; exit $$s; } | jq -r -f tools/tflint/findings.jq'

lint-terraform-docs:
	@$(TASK) $@ '$(call tf-dirs,$(TF_DOCS_GLOBS)) | xargs -r -n1 $(TERRAFORM_DOCS) --output-check 2>&1 \
		| sed -E "s|^Error: (.*) is out of date$$|\1:1: [terraform-docs] the generated section is out of date. Fix: make gen|"'

# `terraform validate`, then the tests of the module (`terraform test` on
# tests/*.tftest.hcl), which plan against a mock of the AWS provider. Needs
# `terraform init`, which downloads the providers.
validate-terraform:
	@$(TASK) $@ '$(call tf-dirs,$(TF_GLOBS)) | xargs -r tools/scripts/terraform-validate.sh'

# The environments (infra/live/): the units that Terragrunt runs, one state
# each, for stg and prd (TPL-0015). The steps are in tools/scripts/infra.sh.

CHECK_TARGETS += lint-infra-live test-infra-findings test-infra-callers test-infra-egress test-infra-collector \
	test-infra-alarms test-infra-steady test-infra-hours test-smoke-deployed
CHECK_ALL_TARGETS += validate-live rehearse-infra test-collector-image

# The checks that run Terraform share a runner in CI (Makefile).
CHECK_GROUPS += infra
CHECK_GROUP_infra := validate-terraform validate-live rehearse-infra

INFRA := tools/scripts/infra.sh

# What an environment is made of: a change to it starts the checks that run
# every unit. The units read what make gen writes from the contracts: the
# subscriptions from contracts/events/, and the APIs that each caller may
# call from contracts/http/. The unit identity reads the path of the callback
# of the web server from its code.
LIVE_SOURCES := "infra/live/*" "infra/modules/*" "contracts/events/*" "contracts/http/*" "tools/scripts/infra.sh" \
	"tools/scripts/infra-findings.sh" "tools/scripts/infra-callers.sh" "tools/scripts/infra-egress.sh" \
	"tools/scripts/infra-collector.sh" "tools/scripts/infra-alarms.sh" "tools/scripts/infra-hours.sh" \
	"tools/scripts/infra-hours.jq" "frontend/src/lib/session/cookies.ts"

.PHONY: infra-lock infra-bootstrap infra-plan deploy infra-start infra-stop smoke-inputs smoke-deployed

# The shape of the tree: every environment has the same units, every unit has
# a definition, and every bounded context has a unit.
lint-infra-live:
	@$(TASK) $@ 'if [ -n "$$($(FILES) "infra/live/*" "backend/cmd/*" "tools/scripts/infra.sh")" ]; then $(INFRA) lint; fi'

# The script that turns a log of Terragrunt into findings, tried on recorded
# logs: a unit that is wrong, and a registry that cannot be reached.
test-infra-findings:
	@$(TASK) $@ 'if [ -n "$$($(FILES) "tools/scripts/infra-findings.sh" "tools/tests/infra_findings_test.sh")" ]; then tools/tests/infra_findings_test.sh; fi'

# The script that compares the rules on port 8080 of the security groups of the
# tasks with the lists of infra/callers/, tried on the rules that the
# rehearsal of the samples applied: a rule of the group that every task joins,
# a caller that no list names, a missing call, and rules wider than a call.
test-infra-callers:
	@$(TASK) $@ 'if [ -n "$$($(FILES) "tools/scripts/infra-callers.sh" "tools/tests/infra_callers_test.sh")" ]; then tools/tests/infra_callers_test.sh; fi'

# The script that finds the rules of the security groups of the tasks that
# name an address outside the VPC, tried on the rules that the rehearsal of
# the samples applied: a context that reaches the internet, web tasks with
# more than HTTPS, the group that every task joins beyond Amazon S3, and a
# group of the tasks that accepts an address range.
test-infra-egress:
	@$(TASK) $@ 'if [ -n "$$($(FILES) "tools/scripts/infra-egress.sh" "tools/tests/infra_egress_test.sh")" ]; then tools/tests/infra_egress_test.sh; fi'

# The script that checks the task definitions of the services for the
# collector of OpenTelemetry (TPL-0035), tried on the containers that the
# rehearsal of the samples registered: a task definition without a
# collector, processes that do not send to it or do not wait for it, a
# collector that is not essential or of another image, and no task
# definition at all.
test-infra-collector:
	@$(TASK) $@ 'if [ -n "$$($(FILES) "tools/scripts/infra-collector.sh" "tools/tests/infra_collector_test.sh")" ]; then tools/tests/infra_collector_test.sh; fi'

# The script that checks the alarms of an environment (infra/modules/monitoring,
# TPL-0035), tried on the facts that the rehearsal of the samples read: a
# service, a dead-letter queue, or a rule without its alarm, the target of a
# rule without a dead-letter queue or a retry policy, the dead-letter queue of
# a target without its alarm or with a policy that does not let EventBridge
# send to it, an alarm that does not notify the topic on ALARM or on OK,
# policies of the topic or of its key that do not let CloudWatch and
# EventBridge publish, a topic that is not encrypted, no rule of a failed
# deployment, and nothing read.
test-infra-alarms:
	@$(TASK) $@ 'if [ -n "$$($(FILES) "tools/scripts/infra-alarms.sh" "tools/tests/infra_alarms_test.sh")" ]; then tools/tests/infra_alarms_test.sh; fi'

# The verdict of the last step of a deployment, whether each service of the
# cluster is steady on the deployment that the apply started (TPL-0035),
# tried on answers of ECS in the form of its API Reference: a deployment
# that completed, one in progress, one that was rolled back, one that failed
# without a rollback, a service that wants no task, a service with two
# deployments, a service that the apply left alone, the times of the AWS
# CLI, a cluster without services, and the lines that a person reads. The
# rehearsal does not run the step (tools/scripts/infra.sh).
test-infra-steady:
	@$(TASK) $@ 'if [ -n "$$($(FILES) "tools/scripts/infra-steady.sh" "tools/scripts/infra-steady.jq" "tools/tests/infra_steady_test.sh")" ]; then tools/tests/infra_steady_test.sh; fi'

# What `make infra-start` and `make infra-stop` do to the services of a
# cluster outside its working hours (TPL-0034), tried with a stand-in for the
# AWS CLI on the scheduled actions in the form of the API Reference: each
# service goes to the count of its action, a service without its action
# stops the script before it changes anything, the action of another cluster
# does not count, and an environment without working hours is refused. Also
# the rule rehearse/hours of the rehearsal, on the same actions as facts.
test-infra-hours:
	@$(TASK) $@ 'if [ -n "$$($(FILES) "tools/scripts/infra-hours.sh" "tools/scripts/infra-hours.jq" "tools/scripts/infra.sh" "tools/tests/infra_hours_test.sh")" ]; then tools/tests/infra_hours_test.sh; fi'

# The smoke test of an environment in AWS (TPL-0035), tried with stand-ins
# for the AWS CLI, pnpm, Playwright, and curl, on answers in the form of the
# API References of Amazon Cognito and CloudWatch Logs: the refusal of prd,
# the user of the run, deleted also when a scenario fails, the users that
# runs which died left, a file of Playwright that holds the password, and the
# wait for the record of the sending of each mail, which counts no line of
# another aggregate and no line that did not succeed.
test-smoke-deployed:
	@$(TASK) $@ 'if [ -n "$$($(FILES) "tools/scripts/smoke-deployed.sh" "tools/scripts/smoke-deployed.jq" "tools/scripts/infra.sh" "tools/tests/smoke_deployed_test.sh")" ]; then tools/tests/smoke_deployed_test.sh; fi'

# The image of the collector of OpenTelemetry (infra/collector, TPL-0035):
# built as images.sh builds it, which checks that the collector accepts its
# configuration, then run as a task runs it, with one span and one metric
# sent through it to a stand-in of the OTLP endpoints of X-Ray and
# CloudWatch, which AWS Emulator does not serve (tools/tests/otlp-standin).
# It needs Docker and neither the emulator nor Terraform, so it runs with the
# other slow checks, not in the group infra. See tools/scripts/collector-image.sh.
COLLECTOR_SOURCES := "infra/collector" "tools/scripts/collector-image.sh" "tools/scripts/images.sh" "tools/tests/otlp-standin"
test-collector-image:
	@$(TASK) $@ 'if [ -n "$$($(FILES) $(COLLECTOR_SOURCES))" ]; then tools/scripts/collector-image.sh test; fi'

# `terraform validate` of every unit, as Terragrunt builds it, with the
# outputs of the other units mocked. One environment stands for all, because
# they have the same units (lint-infra-live). It needs no account and no Docker;
# `terraform init` downloads the providers.
validate-live:
	@$(TASK) $@ 'if [ -n "$$($(FILES) $(LIVE_SOURCES))" ]; then $(INFRA) validate; fi'

# The rehearsal of an environment without an AWS account: the units of stg
# are applied to AWS Emulator, in the order of a deployment, and the units of
# prd are planned against it. A module that does not apply, a unit that reads
# an output that another unit does not have, or a value of an env.hcl that a
# module rejects fails here (TPL-0017). So does a rule on port 8080 between the
# groups of the tasks of stg that the lists of infra/callers/ do not name, or a
# call that they name without its rules (TPL-0033), and a rule of those groups
# that names an address outside the VPC, but the HTTPS of the web tasks to any
# address and that of every task to Amazon S3 (TPL-0030). So does a task
# definition of a service of stg without the collector of OpenTelemetry, or
# with a process that does not send to it (TPL-0035), and a service, a
# dead-letter queue, or a rule of stg without its alarm, the target of a rule
# that keeps nothing that it cannot deliver, or an alarm or a failed
# deployment that cannot reach the topic of the alarms (TPL-0035).
# make/aws.mk starts the emulator first.
rehearse-infra:
	@$(TASK) $@ 'if [ -n "$$($(FILES) $(LIVE_SOURCES))" ]; then $(INFRA) rehearse; fi'

infra-lock: ## Update the lock file of the providers after a change to infra/live/providers.hcl
	@$(INFRA) lock

# The targets below reach AWS, with the credentials of the environment ENV.

infra-bootstrap: ## Once per account, as an administrator: the state bucket and the roles of GitHub Actions (ENV=stg)
	@$(INFRA) bootstrap "$(ENV)"

infra-plan: ## Plan every unit of an environment (ENV=stg)
	@$(INFRA) plan "$(ENV)"

deploy: ## Push the images, prepare the database, apply every unit, and wait until every service is steady (ENV=stg)
	@$(INFRA) deploy "$(ENV)"

# Outside the working hours of an environment (TPL-0034), its services run no
# task. These two do what the start and the end of the hours do, at another
# time, and refuse an environment without working hours.

infra-start: ## Start every service outside the working hours, until their next end, and wait until each is steady (ENV=stg)
	@$(INFRA) start "$(ENV)"

infra-stop: ## Stop every service until the next start of the working hours, and wait until each is steady (ENV=stg)
	@$(INFRA) stop "$(ENV)"

# The smoke test after a deployment (TPL-0035): the scenarios of
# frontend/e2e/ tagged @deployed, against the site of the environment, as a
# user of its user pool for the run alone, and the wait for the record of
# the sending of their mails. The workflow Deploy runs it after `make deploy
# ENV=stg`, in a job of its own, as the role github-smoke, which may do what
# the test does and nothing else: the job of the deployment hands it the
# address of the site, the user pool, and the log groups (`make
# smoke-inputs`), because that role reads no state. It refuses prd. See
# docs/guides/deploy.md#the-smoke-test.

smoke-inputs: ## Print the address of the site, the user pool, and the log groups that the smoke test needs (ENV=stg)
	@$(INFRA) smoke-inputs "$(ENV)"

smoke-deployed: ## Run the scenarios tagged @deployed against the site of an environment, and wait for their mails (ENV=stg)
	@$(INFRA) smoke "$(ENV)"
