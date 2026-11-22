package corpus

var people = []string{
	"Lena Osei", "Bartosz Nowicki", "Clara Wendt", "Nils Haugen", "Rosa Ferreira",
	"Mateo Lindgren", "Aiko Brandt", "Jonas Pikkarainen", "Elif Kaya", "Dario Conti",
	"Hanna Moberg", "Victor Lund", "Maja Kowalczyk", "Oskar Riedel", "Leonie Hartmann",
	"Samuel Okafor", "Irene Vasquez", "Tobias Klein", "Anouk de Vries", "Yusuf Demir",
	"Greta Falk", "Paulo Mendes", "Sanna Koivisto", "Felix Morawski", "Chiara Benedetti",
	"Emil Strand", "Noor Haddad", "Lukas Brenner", "Ivana Horvat", "Mikkel Dahl",
}

var teams = []string{
	"Fleet Systems", "Warehouse Software", "Partner Integrations", "Network Operations",
	"Analytics", "Shipper Tools", "Billing Systems", "Mobile Apps",
}

var services = []string{
	"Lodestar", "Halyard", "Granary", "Bellwether", "Sextant", "Marlin", "Larkspur", "Wren",
}

var serviceRoles = map[string]string{
	"Lodestar":   "route planning service",
	"Halyard":    "carrier booking gateway",
	"Granary":    "inventory snapshot store",
	"Bellwether": "metrics and alerting pipeline",
	"Sextant":    "geocoding and address validation service",
	"Marlin":     "label and manifest printing service",
	"Larkspur":   "customer notification service",
	"Wren":       "driver mobile app backend",
}

var components = []string{
	"the route optimiser", "the tariff lookup", "the pallet scanner adapter",
	"the label print queue", "the inbound reconciliation job", "the partner webhook sender",
	"the telemetry partitioner", "the address cache", "the dock scheduling screen",
	"the carrier rate importer", "the proof-of-delivery uploader", "the shipment search index",
}

var vendors = []string{
	"Brightwater Telematics", "Coldharbour Packaging", "Ferrous Rail Partners",
	"Ostwind Fuel Cards", "Pellucid Analytics", "Quayside Staffing",
	"Redfern Pallet Co.", "Sundial Insurance Brokers",
}

var vendorServices = map[string]string{
	"Brightwater Telematics":    "vehicle telematics units and the fleet tracking feed",
	"Coldharbour Packaging":     "cartons, void fill and stretch film",
	"Ferrous Rail Partners":     "rail container slots on the northern corridor",
	"Ostwind Fuel Cards":        "fuel cards for the line-haul fleet",
	"Pellucid Analytics":        "the demand forecasting dashboard",
	"Quayside Staffing":         "temporary warehouse staff during peak weeks",
	"Redfern Pallet Co.":        "pallet supply and repair",
	"Sundial Insurance Brokers": "cargo insurance placement",
}

var customers = []string{
	"Aldervik Retail", "Corvo Pharma", "Elmstead Foods", "Gransee Auto Parts",
	"Lumen Home", "Pradera Textiles", "Tessaro Electronics", "Vallon Garden Supply",
}

var sites = []string{"Leipzig", "Graz", "Lyon", "Bologna", "Brno", "Antwerp", "Wrocław", "Linz"}

var outcomes = []string{
	"No behaviour change for customers.",
	"Shipped behind a feature flag.",
	"Rolled out to one site first.",
	"Reviewed by two engineers before merge.",
	"Load-tested against last peak week's traffic.",
	"Documented in the team wiki.",
}

var blockers = []string{
	"review capacity", "a dependency upgrade", "site network access",
	"customer sign-off", "test data from the partner", "a pending security review",
}

var meetingTopics = []string{
	"capacity review", "customer escalation review", "release readiness",
	"vendor performance review", "site throughput review", "architecture guild",
	"peak season planning", "safety committee",
}

var decisionsMeeting = []string{
	"Discussion deferred to the next session.",
	"Agreed to gather two more weeks of data first.",
	"No decision taken.",
	"Owner assigned informally.",
	"Referred to the architecture guild.",
	"Accepted as proposed.",
	"Accepted with a smaller first step.",
}

var designTopics = []struct{ Title, Problem, Option1, Option2, Choice string }{
	{"Address cache eviction", "the address cache grows without bound on long-running workers",
		"a time-based expiry of 24 hours", "a size-capped least-recently-used cache", "the size-capped cache, because hit rates matter more than freshness for addresses"},
	{"Telemetry partitioning", "telemetry writes concentrate on a few hot partitions during morning dispatch",
		"partitioning by vehicle and hour", "partitioning by site and minute", "partitioning by vehicle and hour, which spreads writes evenly"},
	{"Carrier rate imports", "carrier rate files arrive in five different spreadsheet layouts",
		"one parser per carrier", "a mapping table maintained by the commercial team", "the mapping table, so new carriers need no code change"},
	{"Proof-of-delivery images", "proof-of-delivery photos are stored at full resolution",
		"resizing on the device before upload", "resizing in a background job after upload", "resizing on the device, which also cuts mobile data use"},
	{"Dock scheduling conflicts", "two dispatchers can book the same dock door for overlapping slots",
		"optimistic locking on the booking row", "a single booking queue per site", "optimistic locking, with a clear message when a slot was just taken"},
	{"Shipment search", "shipment search slows down once a customer has more than a year of history",
		"an index per customer and month", "archiving old shipments to a separate table", "an index per customer and month, keeping all history searchable"},
	{"Notification batching", "customers receive several status messages within a few minutes for one shipment",
		"batching messages per shipment for five minutes", "sending only the latest status", "batching per shipment, so no status is lost"},
	{"Label printer fallback", "a stalled label printer blocks the packing line until someone notices",
		"failing over to the next printer on the same line", "alerting the shift supervisor after one minute", "failing over automatically and alerting at the same time"},
}

var trainingCourses = []string{
	"Safe forklift operation refresher", "Dangerous goods awareness", "Customs paperwork basics",
	"Using the dock scheduling screen", "First aid at work", "Writing clear incident timelines",
	"Introduction to the route optimiser", "Manual handling and lifting",
}

var projectNames = []string{
	"Northern corridor rail pilot", "Returns hub consolidation", "Driver app redesign",
	"Customs pre-clearance", "Warehouse scanner replacement", "Shipment tracking search",
	"Fleet electrification study", "Packaging waste reduction",
}
