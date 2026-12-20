#!/usr/bin/env bash
# The rules of the security groups of the tasks of an environment that name
# an address outside the VPC, as its units applied them (TPL-0014, TPL-0030).
# The private subnets have a route to the internet through a NAT gateway, for
# the web tasks, so these rules alone decide what a task reaches out there.
#
# The groups of the tasks are <environment>-services, which every task joins,
# and <environment>-<caller> for web and every context, as in
# infra-callers.sh. A rule that names an IPv4 range, an IPv6 range, or a
# prefix list is a finding, unless it is one of two:
#
#   - <environment>-web sends TCP on port 443 to 0.0.0.0/0: the server signs
#     a person in at the provider of OpenID Connect, which the internet alone
#     reaches (TPL-0030);
#   - <environment>-services sends TCP on port 443 to a prefix list: Amazon S3,
#     through its gateway endpoint (TPL-0014).
#
# So a context reaches no address outside the VPC, the web tasks reach HTTPS
# and no other port, and no group of the tasks accepts an address range.
# Rules that name a security group are not this script's concern.
#
# The rehearsal reads the groups and the rules from AWS Emulator, which keeps
# them and enforces none (tools/scripts/infra.sh). A finding is at the unit
# that created the rule, from the tag Unit of the rule.
#
# Usage: infra-egress.sh <directory of the environment> <groups> <rules>
#   <groups>  one group a line: its ID and its name, separated by a tab
#   <rules>   one rule a line, separated by tabs: the ID of its group,
#             egress or ingress, the protocol, the first and the last port,
#             the ID of the group that it references, its IPv4 range, its
#             IPv6 range, its prefix list, and its tag Unit, such as stg/web;
#             "-" for each that it has not
#
# Run from the root of the repository. Prints the findings, and fails if there
# is one.
set -euo pipefail

environment="${1%/}"
groups="$2"
rules="$3"

{
  awk '{ print "group\t" $0 }' "$groups"
  awk '{ print "rule\t" $0 }' "$rules"
} | awk -F '\t' -v environment="$environment" '
  function place(unit, file, line) {
    file = live "/" unit "/terragrunt.hcl"
    if (unit != "-" && (getline line < file) >= 0) {
      close(file)
      return file
    }
    return environment "/env.hcl"
  }
  function finding(file, message) {
    printf "%s:1: [rehearse/egress] %s\n", file, message
    found = 1
  }
  BEGIN {
    live = environment
    sub(/\/[^\/]*$/, "", live)
    name = environment
    sub(/^.*\//, "", name)
    prefix = name "-"
  }
  $1 == "group" {
    if (index($3, prefix) == 1) {
      group[$2] = substr($3, length(prefix) + 1)
    }
    next
  }
  $1 == "rule" {
    if (!($2 in group)) next
    owner = group[$2]
    if ($8 != "-") {
      address = "the address range " $8
    } else if ($9 != "-") {
      address = "the address range " $9
    } else if ($10 != "-") {
      address = "the prefix list " $10
    } else {
      next
    }

    egress = $3 == "egress"
    https = ($4 == "tcp" || $4 == "6") && $5 == 443 && $6 == 443
    if (egress && https && owner == "web" && $8 == "0.0.0.0/0") next
    if (egress && https && owner == "services" && $10 != "-") next

    if (egress) {
      rule = "a rule lets " prefix owner " send to " address
    } else {
      rule = "a rule lets " prefix owner " accept " address
    }
    if (!https) {
      rule = rule " (protocol " $4 ", ports " $5 " to " $6 ")"
    }

    if (!egress) {
      why = "a task accepts what its security groups name, and nothing from an address range: the load balancer is the one entry (TPL-0014)"
    } else if (owner == "web") {
      why = prefix "web may send TCP on port 443 to 0.0.0.0/0 for the provider of OpenID Connect, and nothing else outside the VPC (TPL-0030)"
    } else if (owner == "services") {
      why = prefix "services is the group that every task joins, and reaches outside the VPC the prefix list of Amazon S3 on HTTPS alone (TPL-0014)"
    } else {
      why = "a context reaches no address outside the VPC, though the private subnets have a route to the internet through a NAT gateway; it reaches the AWS services through the endpoints (TPL-0014, TPL-0030)"
    }
    finding(place($11), rule ": " why)
    next
  }
  END {
    exit found
  }
'
