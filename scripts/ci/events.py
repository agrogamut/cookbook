"""Require complete Go results and explicit native execution."""
import argparse
import json
from pathlib import Path

PREFIX = "github.com/madamgy/recipie/"
REQUIRED = {
    "internal/api": ["TestNativeReleaseJourney"],
    "internal/book": ["TestNativeSourceSnapshot", "TestFinalSourceMethodFieldFidelity",
                      "TestFinalSourceNativeBengaliPreference", "TestReaderCopyFooterNativeFonts",
                      "TestReaderFixedTableNativeContinuation", "TestReaderRecipeHalfPageBoundary",
                      "TestTheUnionRemovesTheOrdinaryOutOfBandFill", "TestReaderLiveOutputExclusive",
                      "TestReaderStageFullFixture", "TestReaderReferenceIntroFullFixture",
                      "TestBook1CombinedFixture", "TestOralComponentPDF",
                      "TestOralComponentPDF/B1-43", "TestOralComponentPDF/B1-44",
                      "TestOralComponentPDF/B1-46", "TestOralSourceContinuationPDF",
                      "TestOralSourceContinuationPDF/B1-43/held=false",
                      "TestOralSourceContinuationPDF/B1-44/held=false",
                      "TestOralSourceContinuationPDF/B1-44/held=true",
                      "TestOralSourceContinuationPDF/B1-46/held=false",
                      "TestNativeIndicesHeldReaderPDF", "TestBook1SleepSourcePagination",
                      "TestBook1SleepSourcePagination/B1-47/held=false",
                      "TestBook1SleepSourcePagination/B1-48/held=false",
                      "TestBook1SleepSourcePagination/B1-47/held=true",
                      "TestBook1SleepSourcePagination/B1-48/held=true",
                      "TestParentDOCXBoundaryPDF", "TestParentDOCXBoundaryPDF/held-false",
                      "TestParentDOCXBoundaryPDF/held-true", "TestObservationSourcePrivatePDF",
                      "TestObservationSourcePrivatePDF/native-held-false",
                      "TestObservationSourcePrivatePDF/legacy-held-false",
                      "TestObservationSourcePrivatePDF/native-held-true",
                      "TestObservationSourcePrivatePDF/legacy-held-true",
                      "TestObservationSourcePrivatePDF/explicit-legacy-unbound",
                      "TestGrowthLogProductionLayout", "TestDentalPrivatePDF", "TestBook1FixedDailyPDF",
                      "TestRecordedGrowthPlanCurrentPDF",
                      "TestRecordedGrowthPlanCurrentPDF/held=false/absent",
                      "TestRecordedGrowthPlanCurrentPDF/held=false/plan-only",
                      "TestRecordedGrowthPlanCurrentPDF/held=false/full",
                      "TestRecordedGrowthPlanCurrentPDF/held=false/long",
                      "TestRecordedGrowthPlanCurrentPDF/held=true/absent",
                      "TestRecordedGrowthPlanCurrentPDF/held=true/plan-only",
                      "TestRecordedGrowthPlanCurrentPDF/held=true/full",
                      "TestRecordedGrowthPlanCurrentPDF/held=true/long",
                      "TestOralReturnedReaderComponent", "TestOralReturnedReaderComponent/held=false",
                      "TestOralReturnedReaderComponent/held=true",
                      "TestGrowthRecordComponentBounds", "TestGrowthRecordComponentBounds/native-held-false",
                      "TestGrowthRecordComponentBounds/legacy-held-false", "TestGrowthRecordComponentBounds/native-held-true",
                      "TestGrowthRecordComponentBounds/legacy-held-true",
                      "TestGrowthRecordContinuation", "TestGrowthRecordContinuation/held-false",
                      "TestGrowthRecordContinuation/held-true", "TestGrowthRecordBlankContinuation",
                      "TestGrowthRecordBlankContinuation/complete", "TestGrowthRecordBlankContinuation/orphan",
                      "TestGrowthRecordBlankContinuation/partial", "TestGrowthRecordBlankContinuation/misaligned",
                      "TestGrowthRecordBlankContinuation/following-content", "TestGrowthRecordBlankContinuation/missing-header",
                      "TestGrowthRecordBlankContinuation/reordered-header", "TestGrowthRecordBlankContinuation/wrong-label",
                      "TestResponsiveSourceNativePDF", "TestCompactLegacyPDF",
                      "TestCompactLegacyPDF/book1/populated=false", "TestCompactLegacyPDF/book1/populated=true",
                      "TestCompactLegacyPDF/book2/populated=false", "TestCompactLegacyPDF/book2/populated=true"],
    "internal/bookdocx": ["TestNative", "TestNativeImages", "TestNativeTallRows"],
    "internal/casesource": ["TestFinalSourceActivation"],
    "internal/engine": ["TestFinalSourceSuspectedAllergens"],
    "scripts/release": ["TestReleaseDatabaseInspection"],
}
REQUIRED['internal/book'] += [
    'TestCombinedOmissionProofRejectsBeforeBrowser',
    'TestCombinedOmissionProofTrustedCopy',
    'TestCombinedRecipeProofRejectsBeforeBrowser',
    'TestCombinedNavigationVisibleScopeKeepsSourceSlots',
    'TestCombinedPreparedPairNavigation',
    'TestCombinedOccurrenceCompaction',
    'TestCombinedRecordedPlanConstructorsKeepExactFields',
    'TestCombinedServingReferencesKeepAbsenceAudit',
    'TestCombinedOmissionProofRejectsBeforeBrowser/raw/json_roundtrip',
    'TestCombinedOmissionProofRejectsBeforeBrowser/raw/moved_pair',
    'TestCombinedOmissionProofRejectsBeforeBrowser/raw/lost_notice',
    'TestCombinedOmissionProofRejectsBeforeBrowser/raw/lost_scope',
    'TestCombinedOmissionProofRejectsBeforeBrowser/raw/wrong_owner',
    'TestCombinedOmissionProofRejectsBeforeBrowser/raw/edited_notice',
    'TestCombinedOmissionProofRejectsBeforeBrowser/raw/edited_scope',
    'TestCombinedOmissionProofRejectsBeforeBrowser/prepared/json_roundtrip',
    'TestCombinedOmissionProofRejectsBeforeBrowser/prepared/moved_pair',
    'TestCombinedOmissionProofRejectsBeforeBrowser/prepared/lost_notice',
    'TestCombinedOmissionProofRejectsBeforeBrowser/prepared/lost_scope',
    'TestCombinedOmissionProofRejectsBeforeBrowser/prepared/wrong_owner',
    'TestCombinedOmissionProofRejectsBeforeBrowser/prepared/edited_notice',
    'TestCombinedOmissionProofRejectsBeforeBrowser/prepared/edited_scope',
    'TestCombinedRecipeProofRejectsBeforeBrowser/raw/lost',
    'TestCombinedRecipeProofRejectsBeforeBrowser/raw/module',
    'TestCombinedRecipeProofRejectsBeforeBrowser/raw/entry',
    'TestCombinedRecipeProofRejectsBeforeBrowser/raw/source',
    'TestCombinedRecipeProofRejectsBeforeBrowser/prepared/lost',
    'TestCombinedRecipeProofRejectsBeforeBrowser/prepared/module',
    'TestCombinedRecipeProofRejectsBeforeBrowser/prepared/entry',
    'TestCombinedRecipeProofRejectsBeforeBrowser/prepared/source',
    'TestCombinedPreparedPairNavigation/available',
    'TestCombinedPreparedPairNavigation/none_selected',
    'TestCombinedPreparedPairNavigation/held',
    'TestCombinedOccurrenceCompaction/fields',
    'TestCombinedOccurrenceCompaction/long_fields',
    'TestCombinedOccurrenceCompaction/empty_reference_value',
    'TestCombinedOccurrenceCompaction/stacked_header',
    'TestCombinedOccurrenceCompaction/identity_only',
    'TestCombinedOccurrenceCompaction/writing',
]
REQUIRED['internal/bookdocx'] += [
    'TestDisplayOmissionDigestBindsPrivateState',
    'TestDisplayOmissionDigestAndOccurrenceGuardsCompose',
    'TestDisplayOmissionDigestBindsPrivateState/trusted_copy',
    'TestDisplayOmissionDigestBindsPrivateState/lost',
    'TestDisplayOmissionDigestBindsPrivateState/moved',
    'TestDisplayOmissionDigestBindsPrivateState/id',
    'TestDisplayOmissionDigestBindsPrivateState/module',
    'TestDisplayOmissionDigestBindsPrivateState/entry',
    'TestDisplayOmissionDigestBindsPrivateState/source',
    'TestDisplayOmissionDigestBindsPrivateState/date',
    'TestDisplayOmissionDigestBindsPrivateState/role',
    'TestDisplayOmissionDigestBindsPrivateState/scope',
]

EXPECTED_SKIPS = {
    (PREFIX+"internal/portal", "TestPortalBrowserServer"): "browser fixture disabled",
    (PREFIX+"internal/api/handlers", "TestEveryOfferedAllergenScreensSomething"): "GAP-017 still open:",
}


def validate(events, command_exit, packages):
    errors, skipped = [], []
    terminal, output, started = {}, {}, set()
    for event in events:
        package, test, action = event.get("Package"), event.get("Test", ""), event.get("Action")
        key = package, test
        if action in ("start", "run"):
            started.add(key)
        if action == "output":
            output[key] = output.get(key, "") + event.get("Output", "")
        if action in ("pass", "fail", "skip"):
            if key in terminal:
                errors.append(f"duplicate terminal event: {key}")
            terminal[key] = action
            if action == "fail":
                errors.append(f"failed: {key}")
    if command_exit != 0:
        errors.append(f"whole command exit: {command_exit}")
    for key in terminal.keys()-started:
        errors.append(f"terminal event without a start: {key}")
    for key in started-terminal.keys():
        errors.append(f"unfinished: {key}")
    for package in packages:
        key = package, ""
        if terminal.get(key) == "skip" and "[no test files]" in output.get(key, ""):
            continue
        if terminal.get(key) != "pass":
            errors.append(f"package did not complete: {package}")
    for package, names in REQUIRED.items():
        for name in names:
            if terminal.get((PREFIX+package, name)) != "pass":
                errors.append(f"required native/source test did not pass: {package}/{name}")
    for key, result in terminal.items():
        if result != "skip" or not key[1]:
            continue
        reason = EXPECTED_SKIPS.get(key)
        if reason is None or reason not in output.get(key, ""):
            errors.append(f"unexpected skip: {key}")
        else:
            skipped.append({"package": key[0], "test": key[1], "reason": reason})
    return {"command_exit": command_exit, "test_pass_events": sum(v == "pass" and bool(k[1]) for k, v in terminal.items()),
            "expected_skips": skipped, "errors": errors}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("events", type=Path)
    parser.add_argument("packages", type=Path)
    parser.add_argument("--exit-code", type=int, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    events = [json.loads(line) for line in args.events.read_text().splitlines() if line.strip()]
    result = validate(events, args.exit_code, args.packages.read_text().splitlines())
    args.output.write_text(json.dumps(result, indent=2)+"\n")
    if result["errors"]:
        raise SystemExit("Go result validation failed; see result artifact")


if __name__ == "__main__":
    main()
