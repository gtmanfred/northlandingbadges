package email

import (
	_ "embed"
	"strconv"
)

// WaiverFilename is the attachment name of the hold harmless agreement.
const WaiverFilename = "north-landing-hold-harmless-waiver.pdf"

// waiverPDF is the Hold Harmless, Liability Release and Waiver Agreement sent
// with every badge email.
//
//go:embed assets/hold-harmless-waiver.pdf
var waiverPDF []byte

const (
	// ContactEmail is the membership contact printed in the email footer.
	ContactEmail = "membership@northlanding.net"
	// RulesURL is the full rules page linked from the email.
	RulesURL = "https://www.northlandinghoa.com/"
	// RulesHost is RulesURL as shown to the reader.
	RulesHost = "www.northlandinghoa.com"
	// BathroomCode is the deck bathroom door code.
	BathroomCode = "52021"
)

// rule is one "Label: text" line of a rules section.
type rule struct {
	Label string
	Text  string
}

// ruleSection is a titled group of rules, with an optional intro paragraph.
type ruleSection struct {
	Title string
	Intro string
	Rules []rule
}

// ruleSections is the member-facing rules copy. It is data, not markup, so the
// HTML and plain-text bodies cannot drift apart.
var ruleSections = []ruleSection{
	{
		Title: "General property rules",
		Rules: []rule{
			{"No motorized vehicles", "E-bikes and all other motorized vehicles are prohibited anywhere on North Landing property, including the disc golf course, grounds, trails, and fishing areas. This rule applies to all members and guests. Violations may result in loss of membership."},
		},
	},
	{
		Title: "Disc golf rules",
		Intro: "North Landing is maintained by volunteers. Your help and support in keeping the course clean, safe, and undamaged are greatly appreciated.",
		Rules: []rule{
			{"Trash", "Trash cans are located throughout the course. Please dispose of your trash properly and put the lids back on the cans."},
			{"Pets", "Keep your four-legged disc golf companions on a leash and remember to pick up after them."},
			{"Protect the course", "Do not damage trees, bushes, or other foliage while looking for a disc or trying to improve your position. Take relief to a playable lie as needed. Anyone found damaging North Landing property may lose their membership."},
			{"Respect private property", "North Landing is surrounded by private property. Do not trespass. If your disc lands on neighboring private property, our neighbors will return it to us when found. Trespassing may result in loss of membership and possible legal consequences."},
			{"Label your discs", "Write your name and phone number on your discs to help them find their way home. Even discs that end up swimming with the fishes often make it back!"},
			{"Lake retrieval", "Our retrieval team works the lake regularly. Please do not wade or swim into the lake to retrieve a disc."},
			{"Found discs", "Please deposit found discs in the disc drop slot located in the clubhouse wall on the parking lot side, just to the right of the swimming pool gate. Our disc return team does a fantastic job of retrieving discs and returning them to their owners."},
			{"Be courteous", "Respect others on and around the course, including people fishing, walking pets, and visiting the property."},
			{"Follow the rules", "Please follow all course rules posted on Disc Golf Scene and communicated by North Landing."},
		},
	},
	{
		Title: "Grounds & fishing rules",
		Intro: "North Landing's grounds and lake are private property and maintained by volunteers. Please respect the property and follow all applicable rules.",
		Rules: []rule{
			{"Fishing license", "Anyone age 16 or older must have a valid Georgia fishing license."},
			{"Catch and release", "Fishing is catch-and-release only."},
			{"Members and guests", "Lake access is restricted to eligible North Landing members and their guests. Members must accompany their guests."},
			{"No net fishing", "Fishing with nets is prohibited."},
			{"No swimming", "Swimming in the lake is strictly prohibited."},
			{"Boats and motors", "Gasoline and electric motors, including trolling motors, and remote-control watercraft, are prohibited. Only permitted non-motorized watercraft may be used. A Coast Guard-approved flotation device must be provided for each person in a boat."},
			{"Bait and fishing methods", "Commercially purchased minnows and jug fishing are prohibited."},
			{"Lake hours", "6 AM–11 PM. Lake access is not permitted after 11:00 p.m."},
			{"Protect the property", "Do not move rocks along the dam. Dispose of trash properly and keep the lake, shoreline, dock, and parking lot clean."},
			{"Respect neighboring property", "The properties surrounding North Landing are private. Do not trespass. Our neighbors have security cameras, and violations may result in loss of membership and possible legal consequences."},
			{"Follow regulations", "All applicable Georgia fishing and wildlife regulations must be followed."},
		},
	},
}

// membershipYear is the season printed in the copy: the registration's season
// when known, otherwise the expiration year. Zero (founders, who never expire
// and carry no season) means "print no year".
func membershipYear(seasonYear, expiresYear int) int {
	if seasonYear != 0 {
		return seasonYear
	}
	return expiresYear
}

// yearWord is " 2027"-style text, or "" when there is no year.
func yearWord(year int) string {
	if year == 0 {
		return ""
	}
	return strconv.Itoa(year)
}
