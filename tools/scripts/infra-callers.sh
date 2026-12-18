#!/usr/bin/env bash
# The rules on port 8080 of the security groups of the tasks of an
# environment, as its units applied them, against the APIs that each caller
# may call: infra/callers/<caller>.gen.json, which make gen writes from
# x-callers of the API documents (TPL-0033).
#
# The groups of the tasks are <environment>-services, which every task joins,
# and <environment>-<caller> for each list: web and every context. Each API
# that a list names needs two rules, each TCP on 8080 alone: the egress of the
# group of the caller to the group of the API, and the ingress on the group of
# the API from the group of the caller. Every other rule of these groups that
# lets port 8080 through is a finding: a rule of the group that every task
# joins, a rule between two groups that no list joins, a rule wider than TCP on
# 8080, and a rule that names an address range, a prefix list, or a group of
# no caller. Rules on other ports, such as PostgreSQL or HTTPS to the
# endpoints, are not this script's concern.
#
# The rehearsal reads the groups and the rules from AWS Emulator, which keeps
# them and enforces none (tools/scripts/infra.sh). A finding about a rule is
# at the unit that created it, from the tag Unit of the rule; a finding about
# a missing rule is at the list that names the call.
#
# Usage: infra-callers.sh <directory of the environment> <groups> <rules>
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
  for file in infra/callers/*.gen.json; do
    [ -f "$file" ] || continue
    caller=$(basename "$file" .gen.json)
    printf 'caller\t%s\n' "$caller"
    jq -r --arg caller "$caller" '.apis[] | "call\t\($caller)\t\(.)"' "$file"
  done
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
    printf "%s:1: [rehearse/callers] %s\n", file, message
    found = 1
  }
  BEGIN {
    live = environment
    sub(/\/[^\/]*$/, "", live)
    name = environment
    sub(/^.*\//, "", name)
    prefix = name "-"
    port = 8080
  }
  $1 == "caller" {
    caller[$2] = 1
    next
  }
  $1 == "call" {
    calls[++count] = $2 SUBSEP $3
    want["egress" SUBSEP $2 SUBSEP $3] = 1
    want["ingress" SUBSEP $3 SUBSEP $2] = 1
    next
  }
  $1 == "group" {
    if (index($3, prefix) == 1) {
      party = substr($3, length(prefix) + 1)
      group[$2] = party
      exists[party] = 1
    }
    next
  }
  $1 == "rule" {
    if (!($2 in group)) next
    owner = group[$2]
    protocol = $4
    all = protocol == "-1" || protocol == "all"
    tcp = protocol == "tcp" || protocol == "6"
    if (!all && !(tcp && $5 + 0 <= port && $6 + 0 >= port)) next

    egress = $3 == "egress"
    peer = ""
    if ($7 != "-") {
      if ($7 in group) {
        peer = group[$7]
        other = prefix peer
      } else {
        other = "the group " $7 ", of no caller"
      }
    } else if ($8 != "-") {
      other = "the address range " $8
    } else if ($9 != "-") {
      other = "the address range " $9
    } else if ($10 != "-") {
      other = "the prefix list " $10
    } else {
      other = "nothing that it names"
    }

    exact = tcp && $5 == port && $6 == port
    key = (egress ? "egress" : "ingress") SUBSEP owner SUBSEP peer
    if (peer != "" && exact && (key in want)) {
      seen[key] = 1
      next
    }

    if (egress) {
      rule = "a rule lets " prefix owner " send to port " port " of " other
      from = owner
      to = peer
    } else {
      rule = "a rule lets " prefix owner " accept port " port " from " other
      from = peer
      to = owner
    }
    if (!exact) {
      rule = rule " (protocol " protocol ", ports " $5 " to " $6 ")"
    }

    if (owner == "services" || peer == "services") {
      why = prefix "services is the group that every task joins, and no rule of it may name port " port ", or every task could call every API"
    } else if (peer == "") {
      why = "only the group of a caller may reach port " port " of an API, and a caller only the groups of the APIs that its list names"
    } else if (key in want) {
      why = "the list names the call, and its rule lets TCP on port " port " through alone"
    } else if (from in caller) {
      why = "infra/callers/" from ".gen.json does not name the API " to
    } else {
      why = from " has no list in infra/callers/, so it calls no API"
    }
    finding(place($11), rule ": " why " (TPL-0033)")
    next
  }
  END {
    for (i = 1; i <= count; i++) {
      split(calls[i], call, SUBSEP)
      from = call[1]
      to = call[2]
      file = "infra/callers/" from ".gen.json"
      if (!(from in exists) || !(to in exists)) {
        finding(file, "the list names the API " to ", and " name " has no security group " prefix (from in exists ? to : from))
        continue
      }
      if (!(("egress" SUBSEP from SUBSEP to) in seen)) {
        finding(file, "the list names the API " to ", and no rule lets " prefix from " send to port " port " of " prefix to ": the unit of " from " creates it from this list (TPL-0033)")
      }
      if (!(("ingress" SUBSEP to SUBSEP from) in seen)) {
        finding(file, "the list names the API " to ", and no rule lets " prefix to " accept port " port " from " prefix from ": the unit of " from " creates it from this list (TPL-0033)")
      }
    }
    exit found
  }
'
