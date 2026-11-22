package corpus

import (
	"fmt"
	"strings"
	"time"
)

// Doc is one generated filler file
type Doc struct {
	Name string
	Kind string
	Body string
}

type kind struct {
	name string
	gen  func(r *Rand, n int) Doc
}

var kinds = []kind{
	{"sprint-reports", sprintReports},
	{"meeting-minutes", meetingMinutes},
	{"ticket-export", ticketExport},
	{"design-note", designNote},
	{"service-runbook", serviceRunbook},
	{"incident-reviews", incidentReviews},
	{"vendor-reviews", vendorReviews},
	{"project-status", projectStatus},
	{"training-records", trainingRecords},
	{"site-newsletter", siteNewsletter},
}

func targetChars(r *Rand) int { return r.Between(3000, 5600) }

func startDate(r *Rand) time.Time {
	return time.Date(2025, time.January, 6, 0, 0, 0, 0, time.UTC).AddDate(0, 0, r.IntN(600))
}

func iso(t time.Time) string { return t.Format("2006-01-02") }

func slug(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	dash := false
	for _, c := range s {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			b.WriteRune(c)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

func capFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func bullets(b *strings.Builder, items []string) {
	for _, it := range items {
		fmt.Fprintf(b, "- %s\n", it)
	}
}

// sprintReports: one team's consecutive two-week sprints
func sprintReports(r *Rand, n int) Doc {
	team := Pick(r, teams)
	sprint := r.Between(8, 40)
	day := startDate(r)
	target := targetChars(r)
	var b strings.Builder
	fmt.Fprintf(&b, "# Sprint Reports: %s\n\nKept by %s. One entry per two-week sprint.\n", team, Pick(r, people))
	goals := []string{
		"reduce the time %s takes on the morning dispatch run",
		"move %s off the deprecated client library",
		"make %s safe to retry after a timeout",
		"add dashboards for %s ahead of peak season",
		"split %s into one worker per site",
		"cut the error rate of %s by half",
	}
	verbs := []string{"refactored", "instrumented", "covered with tests", "documented", "profiled", "simplified"}
	good := []string{
		"Pairing shortened code reviews noticeably.",
		"Daily check-ins stayed under ten minutes.",
		"Releases went out on the planned days.",
		"The new test fixtures saved time on every change.",
		"A site gave quick feedback on the pilot build.",
	}
	improve := []string{
		"Estimates were too optimistic again.",
		"Too much work started at once in the second week.",
		"Review requests sat unanswered over the weekend.",
		"Test data was hard to obtain.",
		"Two tasks turned out to depend on each other late in the sprint.",
	}
	for k := 0; k == 0 || b.Len() < target; k++ {
		end := day.AddDate(0, 0, 13)
		fmt.Fprintf(&b, "\n## Sprint %d, %s to %s\n\n", sprint+k, iso(day), iso(end))
		fmt.Fprintf(&b, "Goal: "+Pick(r, goals)+".\n\n", Pick(r, components))
		b.WriteString("Completed:\n\n")
		for _, c := range Sample(r, components, r.Between(3, 5)) {
			fmt.Fprintf(&b, "- %s %s by %s. %s\n", capFirst(c), Pick(r, verbs), Pick(r, people), Pick(r, outcomes))
		}
		fmt.Fprintf(&b, "\nCarried over: %s, blocked on %s.\n\n", Pick(r, components), Pick(r, blockers))
		fmt.Fprintf(&b, "Story points %d, bugs closed %d, deploys %d. Went well: %s To improve: %s\n",
			r.Between(18, 45), r.Between(2, 15), r.Between(3, 20), Pick(r, good), Pick(r, improve))
		day = end.AddDate(0, 0, 1)
	}
	return Doc{fmt.Sprintf("sprint-reports-%s-%04d.md", slug(team), n), "sprint-reports", b.String()}
}

// meetingMinutes: one recurring meeting, roughly monthly
func meetingMinutes(r *Rand, n int) Doc {
	topic := Pick(r, meetingTopics)
	group := Sample(r, people, 9)
	day := startDate(r)
	target := targetChars(r)
	lines := []string{
		"%s raised %s in the context of the %s service.",
		"%s presented a month of figures on %s for %s.",
		"%s asked whether %s could be simplified before the next %s release.",
		"%s reported that %s behaved as expected in the last %s test.",
		"%s suggested reviewing %s together with the %s owners.",
	}
	acts := []string{"review %s and report back", "draft a proposal for %s", "collect a month of data on %s", "check %s with the site leads"}
	var b strings.Builder
	fmt.Fprintf(&b, "# Minutes: %s\n\nStanding members: %s.\n", capFirst(topic), strings.Join(group[:6], ", "))
	for k := 0; k == 0 || b.Len() < target; k++ {
		present := Sample(r, group, r.Between(4, 7))
		fmt.Fprintf(&b, "\n## Meeting of %s\n\nChair: %s. Present: %s.\n\n", iso(day), present[0], strings.Join(present, ", "))
		for _, i := range Sample(r, []int{0, 1, 2, 3, 4}, r.Between(2, 4)) {
			fmt.Fprintf(&b, "- "+lines[i]+" %s\n", Pick(r, present), Pick(r, components), Pick(r, services), Pick(r, decisionsMeeting))
		}
		b.WriteString("\nActions:\n\n")
		for _, c := range Sample(r, components, r.Between(1, 3)) {
			fmt.Fprintf(&b, "- %s to %s by %s.\n", Pick(r, present), fmt.Sprintf(Pick(r, acts), c), iso(day.AddDate(0, 0, r.Between(7, 21))))
		}
		day = day.AddDate(0, 0, r.Between(25, 35))
	}
	return Doc{fmt.Sprintf("minutes-%s-%04d.md", slug(topic), n), "meeting-minutes", b.String()}
}

// ticketExport: a plain export of closed support tickets
func ticketExport(r *Rand, n int) Doc {
	target := targetChars(r)
	day := startDate(r)
	var b strings.Builder
	fmt.Fprintf(&b, "# Support Ticket Export, Batch %04d\n\nExported %s by %s. Closed tickets only.\n\n| Ticket | Opened | Customer | Component | Status | Owner |\n|---|---|---|---|---|---|\n", n, iso(day.AddDate(0, 0, 30)), Pick(r, people))
	counts := map[string]int{}
	rows := 0
	for b.Len() < target-350 {
		c := Pick(r, components)
		counts[c]++
		rows++
		status := Pick(r, []string{"Resolved", "Resolved", "Resolved", "Closed, no fault found", "Closed, duplicate", "Resolved with workaround"})
		fmt.Fprintf(&b, "| SUP-%04d-%03d | %s | %s | %s | %s | %s |\n", n, rows, iso(day.AddDate(0, 0, rows/3)), Pick(r, customers), c, status, Pick(r, people))
	}
	top, max := "", 0
	for _, c := range components {
		if counts[c] > max {
			top, max = c, counts[c]
		}
	}
	fmt.Fprintf(&b, "\n## Summary\n\nThis batch holds %d tickets, all closed within the agreed response window. None was escalated to an incident review. The most reported component was %s, with %d tickets.\n", rows, top, max)
	return Doc{fmt.Sprintf("support-tickets-batch-%04d.md", n), "ticket-export", b.String()}
}

// designNote: one decision record with distinct sections
func designNote(r *Rand, n int) Doc {
	t := Pick(r, designTopics)
	team := Pick(r, teams)
	var b strings.Builder
	fmt.Fprintf(&b, "# DN-%04d: %s\n\nStatus: %s\nAuthor: %s\nReviewers: %s\nDate: %s\n\n",
		n, t.Title, Pick(r, []string{"Accepted", "Accepted", "Proposed", "Superseded"}), Pick(r, people), strings.Join(Sample(r, people, 2), ", "), iso(startDate(r)))
	fmt.Fprintf(&b, "## Context\n\nToday %s. The %s team sees the effect most during %s, when %s also carries its heaviest load. The problem has been raised in two consecutive capacity reviews.\n\n",
		t.Problem, team, Pick(r, []string{"the morning dispatch run", "month-end reporting", "peak weeks before the holidays", "site onboarding"}), Pick(r, services))
	b.WriteString("## Measurements\n\n| Measure | Today | Target |\n|---|---|---|\n")
	fmt.Fprintf(&b, "| p95 latency, ms | %d | %d |\n| Errors per day | %d | %d |\n| Storage, GB | %d | %d |\n| Support tickets per month | %d | %d |\n\n",
		r.Between(300, 2400), r.Between(80, 300), r.Between(20, 400), r.Between(0, 20), r.Between(50, 900), r.Between(20, 400), r.Between(10, 90), r.Between(0, 10))
	pros := []string{"small change to existing code", "easy to roll back", "no new infrastructure", "well understood by the team", "measurable within a week"}
	cons := []string{"needs a short migration", "adds a moving part to operate", "only solves part of the problem", "needs agreement from another team", "harder to test locally"}
	fmt.Fprintf(&b, "## Options\n\n### Option 1: %s\n\nFor: %s. Against: %s.\n\n### Option 2: %s\n\nFor: %s. Against: %s.\n\n### Option 3: monitoring only\n\nFor: no code change. Against: the problem remains.\n\n",
		capFirst(t.Option1), strings.Join(Sample(r, pros, 2), ", "), strings.Join(Sample(r, cons, 1), ", "),
		capFirst(t.Option2), strings.Join(Sample(r, pros, 2), ", "), strings.Join(Sample(r, cons, 2), ", "))
	fmt.Fprintf(&b, "## Decision\n\nWe choose %s.\n\n## Rollout plan\n\n", t.Choice)
	site := Pick(r, sites)
	steps := []string{
		fmt.Sprintf("Ship the change behind a flag to the %s site.", site),
		fmt.Sprintf("Compare error rates at %s for one week against the other sites.", site),
		"Enable the change for all sites outside peak hours.",
		"Remove the old code path after two clean weeks.",
		fmt.Sprintf("Update the %s runbook.", Pick(r, services)),
	}
	for i, s := range steps {
		fmt.Fprintf(&b, "%d. %s\n", i+1, s)
	}
	fmt.Fprintf(&b, "\n## Consequences\n\n- The migration is estimated at %d engineer-days.\n- The change is reversible within one release.\n- %s reviews the outcome after %d weeks.\n\n## Open questions\n\n- Does %s need the same change?\n- Who owns the dashboard once the pilot ends?\n",
		r.Between(2, 12), Pick(r, people), r.Between(2, 8), Pick(r, services))
	return Doc{fmt.Sprintf("dn-%04d-%s.md", n, slug(t.Title)), "design-note", b.String()}
}

// serviceRunbook: one service, distinct sections sampled without repeats
func serviceRunbook(r *Rand, n int) Doc {
	svc := Pick(r, services)
	owner, backup := Pick(r, people), Pick(r, people)
	var b strings.Builder
	fmt.Fprintf(&b, "# Runbook: %s\n\n%s is the %s. Service owner: %s. Backup contact: %s. Last reviewed %s.\n\n",
		svc, svc, serviceRoles[svc], owner, backup, iso(startDate(r)))
	b.WriteString("## Alerts\n\n| Alert | Threshold | First step |\n|---|---|---|\n")
	alerts := []string{
		fmt.Sprintf("| High error rate | %d%% of requests over 5 minutes | check the last deploy and roll back if it is under an hour old |", r.Between(2, 10)),
		fmt.Sprintf("| Slow responses | p95 above %d ms for 10 minutes | check database connection pool usage |", r.Between(200, 900)),
		fmt.Sprintf("| Queue backlog | more than %d messages waiting | scale the workers to the next size |", r.Between(500, 9000)),
		fmt.Sprintf("| Disk usage | above %d%% on any node | clear the local cache directory |", r.Between(75, 92)),
		fmt.Sprintf("| Stale data | no update for %d minutes | check the upstream feed and its credentials |", r.Between(10, 60)),
	}
	for _, a := range Sample(r, alerts, r.Between(3, 5)) {
		b.WriteString(a + "\n")
	}
	b.WriteString("\n## Dashboards\n\n")
	bullets(&b, Sample(r, []string{
		"Request rate and error rate, split by site.",
		"Worker count and queue depth.",
		"Database connections and slow queries.",
		"Upstream feed freshness.",
		"Deploy markers for the last seven days.",
	}, 3))
	b.WriteString("\n## Common procedures\n\n")
	bullets(&b, Sample(r, []string{
		"Restart a single worker from the deployment dashboard; never restart all workers at once.",
		"Clear the local cache only after confirming the upstream store is healthy.",
		fmt.Sprintf("If %s reports stale data, trigger a full refresh from the admin screen.", Pick(r, components)),
		"Before a database migration, announce the window in the operations channel a day ahead.",
		"Record every manual action in the service log with time and reason.",
		"After a rollback, open a ticket so the failed change is reviewed before it is retried.",
		"When responses are slow, check whether a large customer import is running.",
		"Keep at least two workers running at all times, even at night.",
		"Rotate credentials through the secrets store only, never by editing configuration files.",
	}, r.Between(5, 7)))
	b.WriteString("\n## Known issues\n\n")
	bullets(&b, Sample(r, []string{
		"Timeouts can appear for about a minute after a deploy; they clear on their own.",
		fmt.Sprintf("Requests from the %s site arrive in bursts after its nightly network change window.", Pick(r, sites)),
		"The admin screen shows yesterday's totals until the nightly job finishes.",
		"Large customer exports can take several minutes; this is expected.",
	}, r.Between(2, 3)))
	b.WriteString("\n## Recovery after a full outage\n\n")
	for i, s := range []string{
		"Confirm the database is reachable and accepting writes.",
		"Start one worker and watch its logs for five minutes.",
		"Start the remaining workers one at a time.",
		"Replay messages that arrived during the outage from the dead letter view.",
		fmt.Sprintf("Tell %s and customer support that the service is back.", owner),
	} {
		fmt.Fprintf(&b, "%d. %s\n", i+1, s)
	}
	fmt.Fprintf(&b, "\n## Dependencies\n\n%s depends on %s and on %s. A failure in either shows up first as %s.\n",
		svc, Pick(r, services), Pick(r, components), Pick(r, []string{"slow responses", "a growing backlog", "missing labels at the packing line", "late customer notifications"}))
	return Doc{fmt.Sprintf("runbook-%s-%04d.md", slug(svc), n), "service-runbook", b.String()}
}

// incidentReviews: one month of short reviews, each with an ordered timeline
func incidentReviews(r *Rand, n int) Doc {
	day := startDate(r)
	month := day.Format("January 2006")
	target := targetChars(r)
	causes := []string{
		"a configuration change that halved the worker pool",
		"an expired certificate on an internal endpoint",
		"a slow query introduced by a new report",
		"a partner sending duplicate messages after a retry storm",
		"a full disk on one node after log verbosity was raised",
		"a dependency upgrade that changed a default timeout",
	}
	Shuffle(r, causes)
	var b strings.Builder
	fmt.Fprintf(&b, "# Incident Reviews, %s\n\nCompiled by %s. Reviews are listed in the order the incidents happened.\n", month, Pick(r, people))
	for k := 0; k == 0 || b.Len() < target; k++ {
		svc := Pick(r, services)
		cause := causes[k%len(causes)]
		resp := Pick(r, people)
		day = day.AddDate(0, 0, r.Between(1, 6))
		t := time.Date(day.Year(), day.Month(), day.Day(), r.Between(6, 18), r.IntN(60), 0, 0, time.UTC)
		start := t
		events := []string{
			"First alert fired.",
			fmt.Sprintf("%s acknowledged the alert.", resp),
			fmt.Sprintf("%s confirmed only %s was affected.", resp, svc),
			fmt.Sprintf("Cause identified: %s.", cause),
			"Mitigation applied; error rate started to fall.",
			"Customer support told which customers were affected.",
			"Monitoring confirmed recovery; incident closed.",
		}
		var tl strings.Builder
		for _, e := range events {
			fmt.Fprintf(&tl, "- %s %s\n", t.Format("15:04"), e)
			t = t.Add(time.Duration(r.Between(2, 25)) * time.Minute)
		}
		dur := int(t.Sub(start).Minutes())
		fmt.Fprintf(&b, "\n## IR-%04d-%d: %s, %s\n\nSeverity: %s. Duration: %d minutes. Responder: %s.\n\n%s was degraded because of %s. Customers at the %s site saw %s.\n\n%s\n",
			n, k+1, svc, iso(day), Pick(r, []string{"minor", "moderate", "major"}), dur, resp, svc, cause, Pick(r, sites),
			Pick(r, []string{"delayed labels", "late status notifications", "slow shipment search", "missing delivery estimates"}), tl.String())
		fmt.Fprintf(&b, "Follow-up: %s will %s; %s will %s.\n",
			Pick(r, people), Pick(r, []string{"add an alert that catches this earlier", "add a load test that reproduces it"}),
			Pick(r, people), Pick(r, []string{"document the recovery steps in the " + svc + " runbook", "review similar configuration in the other services"}))
	}
	return Doc{fmt.Sprintf("incident-reviews-%s-%04d.md", slug(month), n), "incident-reviews", b.String()}
}

// vendorReviews: consecutive quarterly reviews of one vendor
func vendorReviews(r *Rand, n int) Doc {
	v := Pick(r, vendors)
	y, q := Pick(r, []int{2025, 2026}), r.Between(1, 3)
	target := targetChars(r)
	var b strings.Builder
	fmt.Fprintf(&b, "# Vendor Reviews: %s\n\n%s supplies %s. Account owner: %s.\n", v, v, vendorServices[v], Pick(r, people))
	issues := []string{
		"The %s site reported deliveries arriving outside the booked slot.",
		"Two invoices for the %s site listed the wrong cost centre.",
		"A missed collection at the %s site was rebooked the next day.",
		"Packaging quality at the %s site was raised and resolved.",
	}
	for k := 0; k == 0 || b.Len() < target; k++ {
		fmt.Fprintf(&b, "\n## Q%d %d\n\nReviewed by %s.\n\n| Criterion | Target | Actual |\n|---|---|---|\n", q, y, Pick(r, people))
		fmt.Fprintf(&b, "| On-time delivery | %d%% | %d%% |\n| Order accuracy | %d%% | %d%% |\n| Response to issues | %d hours | %d hours |\n\n",
			r.Between(92, 98), r.Between(85, 99), r.Between(95, 99), r.Between(90, 100), r.Between(4, 24), r.Between(2, 40))
		fmt.Fprintf(&b, "%s %s.\n\n", v, Pick(r, []string{"met most targets this quarter", "missed the delivery target in two months", "improved after the last review", "was stable across all sites"}))
		for _, s := range Sample(r, issues, r.Between(1, 2)) {
			fmt.Fprintf(&b, "- %s\n", fmt.Sprintf(s, Pick(r, sites)))
		}
		if q++; q > 4 {
			q, y = 1, y+1
		}
	}
	return Doc{fmt.Sprintf("vendor-reviews-%s-%04d.md", slug(v), n), "vendor-reviews", b.String()}
}

// projectStatus: consecutive monthly reports on one project
func projectStatus(r *Rand, n int) Doc {
	p := Pick(r, projectNames)
	lead := Pick(r, people)
	day := startDate(r)
	target := targetChars(r)
	site := Pick(r, sites)
	milestones := []string{"Requirements signed off", "Supplier selected", "Pilot at the " + site + " site", "Training complete", "Go-live at all sites"}
	planned := make([]time.Time, len(milestones))
	for i := range milestones {
		planned[i] = day.AddDate(0, 1+i*2, 0)
	}
	risks := []string{
		fmt.Sprintf("Supplier lead times may push the pilot back by %d weeks.", r.Between(2, 8)),
		fmt.Sprintf("Site staff availability during peak weeks is limited to %d people.", r.Between(3, 12)),
		fmt.Sprintf("The integration with %s needs a change on the partner side.", Pick(r, services)),
		fmt.Sprintf("The %s site may need extra network work before go-live.", site),
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Project Status Reports: %s\n\nProject lead: %s. Reports are issued monthly to the steering group.\n", p, lead)
	slip := 0
	for k := 0; k == 0 || b.Len() < target; k++ {
		slip += r.Between(0, 6)
		fmt.Fprintf(&b, "\n## Report of %s\n\nOverall status: %s.\n\n| Milestone | Planned | Forecast |\n|---|---|---|\n", iso(day), Pick(r, []string{"green", "green", "amber", "red"}))
		for i, m := range milestones {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", m, iso(planned[i]), iso(planned[i].AddDate(0, 0, slip)))
		}
		b.WriteString("\nRisks:\n\n")
		bullets(&b, Sample(r, risks, 2))
		day = day.AddDate(0, 1, 0)
	}
	return Doc{fmt.Sprintf("status-%s-%04d.md", slug(p), n), "project-status", b.String()}
}

// trainingRecords: one site's training sessions in date order
func trainingRecords(r *Rand, n int) Doc {
	s := Pick(r, sites)
	day := startDate(r)
	target := targetChars(r)
	covered := []string{
		"why the procedure exists and what went wrong before it did",
		"a walk-through on real equipment",
		"common mistakes seen in the last year",
		"what to record afterwards and where",
		"a short practical check for each participant",
		"how the procedure differs between sites",
	}
	qa := []string{
		"Q: Does this apply to temporary staff? A: Yes, from their first shift.",
		"Q: Who signs the attendance record? A: The trainer; a copy goes to the site office.",
		"Q: How often is the refresher? A: Every two years, or after a change to the procedure.",
		"Q: Can the practical part be done at night? A: Yes, if a trainer is available.",
		"Q: Where are the slides kept? A: In the site training folder on the shared drive.",
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Training Records: %s Site\n\nMaintained by the site office. Sessions are listed by date.\n", s)
	for k := 0; k == 0 || b.Len() < target; k++ {
		fmt.Fprintf(&b, "\n## %s, %s\n\nTrainer: %s. Participants: %d.\n\nCovered:\n\n", Pick(r, trainingCourses), iso(day), Pick(r, people), r.Between(6, 24))
		for _, c := range Sample(r, covered, r.Between(2, 4)) {
			fmt.Fprintf(&b, "- %s\n", capFirst(c))
		}
		fmt.Fprintf(&b, "\n%s\n\nAverage rating %d.%d out of 5 from %d forms.\n", Pick(r, qa), r.Between(3, 4), r.IntN(10), r.Between(5, 20))
		day = day.AddDate(0, 0, r.Between(7, 40))
	}
	return Doc{fmt.Sprintf("training-records-%s-%04d.md", slug(s), n), "training-records", b.String()}
}

// siteNewsletter: one issue, items sampled without repeats
func siteNewsletter(r *Rand, n int) Doc {
	s := Pick(r, sites)
	day := startDate(r)
	items := []struct{ head, text string }{
		{"People", fmt.Sprintf("The site welcomed %d new colleagues this month, mostly in the evening shift. Introductions are on the noticeboard by the canteen.", r.Between(3, 25))},
		{"Operations", fmt.Sprintf("The site now handles inbound freight for %s on weekdays. Booking slots were adjusted to keep the morning free for outbound loads.", Pick(r, customers))},
		{"Facilities", "The car park resurfacing finishes next week. Please use the north entrance until then and allow a few extra minutes."},
		{"Community", fmt.Sprintf("Thanks to %s for organising the charity run, which raised money for a local school's sports equipment.", Pick(r, people))},
		{"Canteen", "The menu changes on Monday after the staff survey, with a second hot option on night shift."},
		{"Operations", "A new dock door was commissioned and is available for bookings from the first of next month."},
		{"Visitors", fmt.Sprintf("%s visited the site to review the packing line layout and will share proposals next month.", Pick(r, people))},
		{"Recycling", "Cardboard recycling rose again, thanks to the new baling machine next to gate 2."},
		{"Safety", fmt.Sprintf("The first aid team is looking for two more volunteers. Ask %s for details.", Pick(r, people))},
		{"Facilities", "Night shift now has its own break room on the first floor, with lockers and a kettle."},
		{"People", fmt.Sprintf("%s completed ten years with the company this month. Cake is in the canteen on Friday.", Pick(r, people))},
		{"Operations", "The forklift charging area moved next to gate 3. Old markings will be painted over this weekend."},
		{"Training", fmt.Sprintf("Places are open on the next %s session. Sign up at the site office.", Pick(r, trainingCourses))},
		{"Customers", fmt.Sprintf("%s thanked the team for handling a short-notice delivery during the last holiday week.", Pick(r, customers))},
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s Site News, %s\n\nEdited by %s.\n\n", s, day.Format("January 2006"), Pick(r, people))
	for _, it := range Sample(r, items, r.Between(8, 12)) {
		fmt.Fprintf(&b, "## %s\n\n%s\n\n", it.head, it.text)
	}
	fmt.Fprintf(&b, "Questions about this newsletter go to the site office.\n")
	return Doc{fmt.Sprintf("site-news-%s-%s-%04d.md", slug(s), day.Format("2006-01"), n), "site-newsletter", b.String()}
}
