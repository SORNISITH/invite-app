package main

// texts [Private]: the words of the invitation, English -> Khmer.
var texts = map[string]string{
	"Dear":                                 "សូមគោរពអញ្ជើញ",
	"Dear guest":                           "ភ្ញៀវកិត្តិយស",
	"Wedding":                              "សិរីមង្គលអាពាហ៍ពិពាហ៍",
	"Engagement":                           "ពិធីភ្ជាប់ពាក្យ",
	"Birthday":                             "ខួបកំណើត",
	"Housewarming":                         "ពិធីឡើងគេហដ្ឋានថ្មី",
	"Event":                                "កម្មវិធី",
	"today":                                "ថ្ងៃនេះ",
	"tomorrow":                             "ថ្ងៃស្អែក",
	"days to go":                           "ថ្ងៃទៀត",
	"Program":                              "កម្មវិធី",
	"Place":                                "ទីកន្លែង",
	"Open the map":                         "បើកផែនទី",
	"Add to my calendar":                   "ដាក់ក្នុងប្រតិទិន",
	"Photos":                               "រូបថត",
	"Will you come?":                       "តើអ្នកនឹងមកចូលរួមទេ?",
	"Yes, we come":                         "បាទ/ចាស មកចូលរួម",
	"Sorry, we cannot":                     "សូមអភ័យទោស មិនបានមក",
	"How many people?":                     "មកប៉ុន្មាននាក់?",
	"A wish for us":                        "សារជូនពរ",
	"Other guests with a link can read it": "ភ្ញៀវផ្សេងទៀតអាចអានសារនេះបាន",
	"Send my answer":                       "ផ្ញើចម្លើយ",
	"Thank you, see you there!":            "សូមអរគុណ ជួបគ្នាក្នុងកម្មវិធី!",
	"Thank you for telling us.":            "សូមអរគុណដែលបានប្រាប់យើង។",
	"You can change your answer below.":    "អ្នកអាចប្តូរចម្លើយខាងក្រោម។",
	"Show this at the entrance":            "សូមបង្ហាញកូដនេះនៅច្រកចូល",
	"Wishes":                               "សារជូនពរពីភ្ញៀវ",
	"Send a gift":                          "ចំណងដៃតាម KHQR",
	"Scan it with your bank app":           "ស្កេនជាមួយកម្មវិធីធនាគាររបស់អ្នក",
	"Please tell us if you can come":       "សូមប្រាប់យើងថាអ្នកអាចមកបានឬទេ",
	"Your table":                           "តុលេខ",
	"Tap to open":                          "ចុចដើម្បីបើក",
	"You are invited":                      "អ្នកត្រូវបានអញ្ជើញ",
	"Play the music":                       "ចាក់តន្ត្រី",
	"Stop the music":                       "បញ្ឈប់តន្ត្រី",
}

var (
	khmerMonths = []string{"មករា", "កុម្ភៈ", "មីនា", "មេសា", "ឧសភា", "មិថុនា", "កក្កដា", "សីហា", "កញ្ញា", "តុលា", "វិច្ឆិកា", "ធ្នូ"}
	khmerDays   = []string{"អាទិត្យ", "ចន្ទ", "អង្គារ", "ពុធ", "ព្រហស្បតិ៍", "សុក្រ", "សៅរ៍"}
	// Traditional colors of the days, Sunday first.
	dayColors = []string{"#a81c2b", "#b8560a", "#6a2c80", "#6b6a14", "#1f6b3a", "#1d4f91", "#6e1836"}
)
