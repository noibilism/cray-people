package learning

import "fmt"

type seedQuestion struct {
	prompt string
	opts   [4]string // the first option is the correct one (the QA suite answers the first option)
}

type seedCourse struct {
	title, category, level string
	mandatory              bool
	months                 int // certificate validity, 0 for none
	minutes                int
	summary                string
	lessons                []string
	qs                     []seedQuestion
}

func generic(title, topic string) []seedQuestion {
	return []seedQuestion{
		{"What is the main purpose of the course " + title + "?", [4]string{"To build practical understanding of " + topic, "To replace the need for company policies", "To certify external auditors", "To track employee working hours"}},
		{"Who should you ask when you are unsure how " + topic + " applies to your work?", [4]string{"Your manager or the responsible team", "A competitor", "Nobody, use your best guess", "A customer"}},
	}
}

var seedCourses = []seedCourse{
	// mandatory compliance programme
	{"AML/CFT Awareness", "Compliance", "beginner", true, 12, 45, "Money laundering and terrorist financing risks, red flags and how to report suspicious activity.",
		[]string{"Why financial crime matters", "Red flags and typologies", "Reporting a suspicious transaction"},
		[]seedQuestion{
			{"What should you do if you suspect a transaction involves the proceeds of crime?", [4]string{"Report it to the compliance officer without alerting the customer", "Tell the customer you are suspicious", "Ignore it if the amount is small", "Wait for the customer to complain"}},
			{"Which of these is a common red flag for money laundering?", [4]string{"Rapid movement of funds with no clear business reason", "A customer who asks about opening hours", "A salary paid on the same day each month", "A customer who pays a utility bill"}},
			{"Tipping off a customer about a suspicious activity report is", [4]string{"Prohibited and may be a criminal offence", "Good customer service", "Required by policy", "Allowed after 30 days"}}}},
	{"Data Protection and Privacy", "Compliance", "beginner", true, 12, 40, "Handling personal data lawfully under NDPR and GDPR: purposes, rights, retention and breach reporting.",
		[]string{"Personal data and lawful bases", "Rights of data subjects", "Breach reporting"},
		[]seedQuestion{
			{"A data breach involving customer records must be", [4]string{"Reported internally at once so the legal deadline can be met", "Kept quiet until it is confirmed in full", "Fixed first and reported next quarter", "Reported only if the media find out"}},
			{"Personal data should be kept", [4]string{"Only as long as needed for the purpose it was collected for", "Forever, in case it is useful", "Until the employee who collected it leaves", "On personal devices for convenience"}}}},
	{"Information Security Awareness", "Security", "beginner", true, 12, 35, "Phishing, passwords, device hygiene and handling confidential information safely.",
		[]string{"Phishing and social engineering", "Passwords and multi-factor authentication", "Working safely away from the office"},
		[]seedQuestion{
			{"You receive an unexpected email asking you to confirm your password. You should", [4]string{"Not click the link and report it to the security team", "Reply with your password to be safe", "Forward it to colleagues as a warning", "Click the link to check if it is real"}},
			{"A strong password is", [4]string{"Long, unique and kept in an approved password manager", "Your birthday followed by 123", "The same one reused on every site", "Written on a sticky note on your screen"}}}},
	{"PCI DSS Awareness", "Security", "intermediate", true, 12, 40, "Protecting cardholder data: what may be stored, how it is secured and what to do when something goes wrong.",
		[]string{"What cardholder data is", "Storing and transmitting card data", "Incident handling"},
		[]seedQuestion{
			{"Which card data must never be stored after authorisation?", [4]string{"The card security code (CVV)", "The last four digits of the card number", "The cardholder's country", "The merchant name"}},
			{"Card numbers sent over public networks must be", [4]string{"Encrypted in transit", "Sent by plain email for speed", "Shortened to eight digits", "Posted to a shared chat"}}}},
	{"Code of Conduct and Ethics", "Compliance", "beginner", true, 24, 30, "How we act with integrity: conflicts of interest, gifts, respect at work and speaking up.",
		[]string{"Our values", "Conflicts of interest and gifts", "Speaking up"},
		[]seedQuestion{
			{"You are offered an expensive gift by a supplier during a tender. You should", [4]string{"Decline it and record the offer", "Accept it and say nothing", "Accept it if it is under a thousand naira", "Ask for a bigger one"}}}},
	{"Anti-Bribery and Corruption", "Compliance", "intermediate", true, 24, 35, "Recognising bribes, facilitation payments and improper benefits, and the duty to refuse and report.",
		[]string{"What counts as a bribe", "Third parties and due diligence", "Refusing and reporting"},
		[]seedQuestion{
			{"A facilitation payment to speed up a routine permit is", [4]string{"Not allowed under our policy", "Fine if it is small", "Fine if everyone does it locally", "Fine if paid in cash"}}}},
	{"Fraud Prevention and Whistleblowing", "Compliance", "intermediate", true, 24, 30, "Spotting internal and external fraud and using the confidential reporting channel safely.",
		[]string{"Types of fraud", "Controls that stop fraud", "Using the whistleblowing line"},
		[]seedQuestion{
			{"People who report wrongdoing in good faith are", [4]string{"Protected from retaliation", "Required to prove it first", "Asked to resign", "Named to the person reported"}}}},
	{"KYC and Customer Due Diligence", "Compliance", "intermediate", true, 12, 45, "Identifying and verifying customers, beneficial owners and politically exposed persons.",
		[]string{"Know your customer basics", "Beneficial ownership and PEPs", "Enhanced due diligence"},
		[]seedQuestion{
			{"Enhanced due diligence applies to", [4]string{"Higher risk customers such as politically exposed persons", "Every customer equally", "Only customers who borrow money", "Only staff accounts"}}}},
	{"Health and Safety at Work", "Workplace", "beginner", true, 24, 25, "Keeping yourself and others safe: emergency exits, incident reporting and ergonomics.",
		[]string{"Your responsibilities", "Emergencies and evacuation", "Reporting incidents"},
		[]seedQuestion{
			{"In a fire alarm you should", [4]string{"Leave by the nearest safe exit and go to the assembly point", "Collect your belongings first", "Use the lift", "Wait at your desk for instructions"}}}},
	{"Sanctions and Financial Crime Screening", "Compliance", "advanced", true, 12, 40, "Screening customers and payments against sanctions lists and handling potential matches.",
		[]string{"Sanctions regimes", "Screening and false positives", "Escalating a match"},
		[]seedQuestion{
			{"A possible sanctions match on a payment should be", [4]string{"Held and escalated to compliance", "Released to avoid delays", "Returned without comment", "Split into smaller payments"}}}},

	// onboarding
	{"Welcome to Cray", "Onboarding", "beginner", false, 0, 30, "Who we are, how we work and where to find help in your first weeks.", []string{"Our story and values", "How the company is organised", "Where to get help"}, generic("Welcome to Cray", "our ways of working")},
	{"Company Policies and Handbook", "Onboarding", "beginner", false, 0, 25, "A tour of the policies every employee should know.", []string{"Where policies live", "The policies that matter most"}, generic("Company Policies and Handbook", "company policies")},
	{"Tools and Systems Setup", "Onboarding", "beginner", false, 0, 20, "Getting your accounts, devices and collaboration tools ready.", []string{"Accounts and access", "Collaboration tools", "Getting IT support"}, generic("Tools and Systems Setup", "our tools")},
	{"Your First 90 Days", "Onboarding", "beginner", false, 0, 30, "Setting goals, building relationships and getting feedback early.", []string{"Setting 30, 60 and 90 day goals", "Building your network"}, generic("Your First 90 Days", "settling in")},

	// leadership
	{"Leading Teams", "Leadership", "intermediate", false, 0, 60, "The core habits of leading a team through change and delivery.", []string{"Setting direction", "Delegation", "Running effective one to ones", "Recognising good work"}, generic("Leading Teams", "team leadership")},
	{"Giving Effective Feedback", "Leadership", "beginner", false, 0, 35, "Make feedback specific, timely and kind.", []string{"Why feedback matters", "A simple feedback model", "Practice scenarios"}, generic("Giving Effective Feedback", "feedback")},
	{"Coaching Conversations", "Leadership", "intermediate", false, 0, 45, "Ask better questions and help people find their own answers.", []string{"Coaching versus telling", "The GROW model", "Common pitfalls"}, generic("Coaching Conversations", "coaching")},
	{"Managing Performance", "Leadership", "intermediate", false, 0, 50, "Set clear expectations, review fairly and handle underperformance.", []string{"Clear expectations", "Mid-year and annual reviews", "Difficult conversations"}, generic("Managing Performance", "performance management")},
	{"Inclusive Leadership", "Leadership", "intermediate", false, 0, 40, "Lead in a way that brings out the best in everyone.", []string{"Bias and its effects", "Inclusive meetings", "Sponsorship"}, generic("Inclusive Leadership", "inclusion")},
	{"Strategic Thinking", "Leadership", "advanced", false, 0, 55, "Connect daily decisions to long term goals.", []string{"Thinking in systems", "Trade-offs and priorities"}, generic("Strategic Thinking", "strategy")},

	// skills and role knowledge
	{"Excel for Finance", "Skills", "intermediate", false, 0, 60, "Formulas, pivots and models for finance work.", []string{"Core formulas", "Pivot tables", "Building a simple model"}, generic("Excel for Finance", "spreadsheet modelling")},
	{"SQL Basics", "Skills", "beginner", false, 0, 50, "Query data with confidence.", []string{"SELECT and filters", "Joins", "Aggregations"}, generic("SQL Basics", "SQL")},
	{"Project Management Essentials", "Skills", "beginner", false, 0, 55, "Plan, track and deliver projects.", []string{"Scope and plan", "Risks and issues", "Reporting status"}, generic("Project Management Essentials", "project management")},
	{"Agile Ways of Working", "Skills", "beginner", false, 0, 40, "Sprints, backlogs and retrospectives in practice.", []string{"Agile principles", "Scrum events", "Working with a backlog"}, generic("Agile Ways of Working", "agile delivery")},
	{"Presentation Skills", "Skills", "beginner", false, 0, 35, "Structure and deliver a clear message.", []string{"Know your audience", "Structure and slides"}, generic("Presentation Skills", "presenting")},
	{"Business Writing", "Skills", "beginner", false, 0, 30, "Write short, clear emails and documents.", []string{"Plain language", "Structuring a document"}, generic("Business Writing", "writing clearly")},
	{"Negotiation Skills", "Skills", "intermediate", false, 0, 45, "Prepare, bargain and close agreements.", []string{"Preparing a position", "Bargaining", "Closing"}, generic("Negotiation Skills", "negotiation")},
	{"Time Management", "Skills", "beginner", false, 0, 25, "Prioritise and protect your focus time.", []string{"Prioritising", "Managing interruptions"}, generic("Time Management", "managing time")},
	{"Customer Service Excellence", "Skills", "beginner", false, 0, 40, "Handle every contact so the customer feels heard.", []string{"Listening", "Resolving complaints", "Following up"}, generic("Customer Service Excellence", "customer service")},
	{"Data Analysis with Python", "Skills", "intermediate", false, 0, 90, "Clean, analyse and chart data with Python.", []string{"Notebooks and pandas", "Cleaning data", "Charts"}, generic("Data Analysis with Python", "data analysis")},
	{"Cloud Security Fundamentals", "Security", "intermediate", false, 0, 60, "Identity, network and data protection in the cloud.", []string{"Shared responsibility", "Identity and access", "Logging and monitoring"}, generic("Cloud Security Fundamentals", "cloud security")},
	{"API Design Basics", "Skills", "intermediate", false, 0, 50, "Design clear, consistent and secure APIs.", []string{"Resources and verbs", "Errors and versioning", "Authentication"}, generic("API Design Basics", "API design")},
	{"Risk Management Basics", "Finance", "beginner", false, 0, 45, "Identify, assess and respond to risk.", []string{"Types of risk", "Risk registers", "Controls"}, generic("Risk Management Basics", "risk management")},
	{"Credit Analysis", "Finance", "advanced", false, 0, 75, "Assess borrowers and structure credit decisions.", []string{"Financial statements", "Ratios", "Structuring a facility"}, generic("Credit Analysis", "credit analysis")},
	{"Treasury Basics", "Finance", "intermediate", false, 0, 50, "Liquidity, funding and foreign exchange for non specialists.", []string{"Liquidity", "FX exposure"}, generic("Treasury Basics", "treasury")},
	{"Payments Ecosystem 101", "Finance", "beginner", false, 0, 40, "How money moves between banks, schemes and wallets.", []string{"Schemes and rails", "Settlement", "Chargebacks"}, generic("Payments Ecosystem 101", "payments")},
	{"Mobile Money Compliance", "Finance", "intermediate", false, 0, 35, "Rules that apply to mobile money services.", []string{"Licensing", "Customer limits", "Reporting"}, generic("Mobile Money Compliance", "mobile money rules")},
	{"Wellbeing and Resilience", "Workplace", "beginner", false, 0, 30, "Look after your energy and ask for help early.", []string{"Stress and energy", "Support available"}, generic("Wellbeing and Resilience", "wellbeing")},
	{"Remote Working Effectively", "Workplace", "beginner", false, 0, 25, "Stay productive and connected when you are not in the office.", []string{"Setting up your space", "Staying connected"}, generic("Remote Working Effectively", "working remotely")},
	{"Diversity, Equity and Inclusion", "Workplace", "beginner", false, 0, 35, "What inclusion means day to day at Cray.", []string{"Understanding bias", "Being an ally", "Reporting concerns"}, generic("Diversity, Equity and Inclusion", "inclusion")},
}

// lessonBody is the text shown for a seeded lesson.
func lessonBody(course seedCourse, lesson string, i int) string {
	return fmt.Sprintf("%s\n\nPart %d of %d in %s.\n\n%s\n\nKey points\n- Read the material carefully and think about how it applies to your own role.\n- Ask your manager or the responsible team if anything is unclear.\n- Mark the lesson complete when you are ready to move on.",
		lesson, i+1, len(course.lessons), course.title, course.summary)
}
