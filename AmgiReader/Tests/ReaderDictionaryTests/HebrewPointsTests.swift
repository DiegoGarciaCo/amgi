import Testing
@testable import ReaderDictionary

struct HebrewPointsTests {
    @Test func stripsVowelPointsAndCantillation() {
        // בְּרֵאשִׁ֖ית (Gen 1:1, with a tipcha accent) → בראשית
        #expect(DictionaryLookupRuntime.strippingHebrewPoints("בְּרֵאשִׁ֖ית") == "בראשית")
        // שָׁלוֹם → שלום
        #expect(DictionaryLookupRuntime.strippingHebrewPoints("שָׁלוֹם") == "שלום")
    }

    @Test func maqafBecomesSpace() {
        // אֶת־הַשָּׁמַיִם → את השמים
        #expect(DictionaryLookupRuntime.strippingHebrewPoints("אֶת־הַשָּׁמַיִם") == "את השמים")
    }

    @Test func leavesOtherScriptsAlone() {
        #expect(DictionaryLookupRuntime.strippingHebrewPoints("שלום") == "שלום")
        #expect(DictionaryLookupRuntime.strippingHebrewPoints("Hello 先生") == "Hello 先生")
    }
}
