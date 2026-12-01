import unittest
from events import EXPECTED_SKIPS, PREFIX, REQUIRED, validate


class EventsTest(unittest.TestCase):
    def complete(self):
        events, packages = [], []
        for package, tests in REQUIRED.items():
            package = PREFIX+package
            packages.append(package)
            events.append(dict(Package=package, Action="start"))
            for test in tests:
                events.extend([dict(Package=package, Test=test, Action="run"), dict(Package=package, Test=test, Action="pass")])
            events.append(dict(Package=package, Action="pass"))
        return events, packages

    def test_complete(self):
        events, packages = self.complete()
        self.assertEqual(validate(events, 0, packages)["errors"], [])

    def test_missing_native_failure_and_interruption(self):
        events, packages = self.complete()
        for mutation in (events[:-1], events[2:], events+[dict(Package=packages[0], Test="Extra", Action="fail")]):
            self.assertTrue(validate(mutation, 0, packages)["errors"])
        self.assertTrue(validate(events, 1, packages)["errors"])

    def test_oral_children_must_pass(self):
        for name in ("TestOralComponentPDF/B1-43", "TestOralComponentPDF/B1-44",
                     "TestOralComponentPDF/B1-46", "TestOralSourceContinuationPDF/B1-43/held=false",
                     "TestOralSourceContinuationPDF/B1-44/held=false",
                     "TestOralSourceContinuationPDF/B1-44/held=true",
                     "TestOralSourceContinuationPDF/B1-46/held=false"):
            for terminal in ("absent", "unfinished", "skip"):
                with self.subTest(child=name, terminal=terminal):
                    events, packages = self.complete()
                    events = [event for event in events if not (
                        event.get("Test") == name and (terminal == "absent" or event["Action"] == "pass"))]
                    if terminal == "skip":
                        events.append(dict(Package=PREFIX+"internal/book", Test=name, Action="skip"))
                    errors = validate(events, 0, packages)["errors"]
                    self.assertIn("required native/source test did not pass: internal/book/"+name, errors)

    def test_held_indices_must_pass(self):
        name = "TestNativeIndicesHeldReaderPDF"
        for terminal in ("absent", "unfinished", "skip"):
            with self.subTest(terminal=terminal):
                events, packages = self.complete()
                events = [event for event in events if not (
                    event.get("Test") == name and (terminal == "absent" or event["Action"] == "pass"))]
                if terminal == "skip":
                    events.append(dict(Package=PREFIX+"internal/book", Test=name, Action="skip"))
                errors = validate(events, 0, packages)["errors"]
                self.assertIn("required native/source test did not pass: internal/book/"+name, errors)

    def test_sleep_pagination_must_pass(self):
        for name in ("TestBook1SleepSourcePagination", "TestBook1SleepSourcePagination/B1-47/held=false",
                     "TestBook1SleepSourcePagination/B1-48/held=false", "TestBook1SleepSourcePagination/B1-47/held=true",
                     "TestBook1SleepSourcePagination/B1-48/held=true"):
            for terminal in ("absent", "unfinished", "skip"):
                with self.subTest(test=name, terminal=terminal):
                    events, packages = self.complete()
                    events = [event for event in events if not (
                        event.get("Test") == name and (terminal == "absent" or event["Action"] == "pass"))]
                    if terminal == "skip":
                        events.append(dict(Package=PREFIX+"internal/book", Test=name, Action="skip"))
                    errors = validate(events, 0, packages)["errors"]
                    self.assertIn("required native/source test did not pass: internal/book/"+name, errors)

    def test_parent_boundary_must_pass(self):
        for name in ("TestParentDOCXBoundaryPDF", "TestParentDOCXBoundaryPDF/held-false",
                     "TestParentDOCXBoundaryPDF/held-true"):
            for terminal in ("absent", "unfinished", "skip"):
                with self.subTest(test=name, terminal=terminal):
                    events, packages = self.complete()
                    events = [event for event in events if not (
                        event.get("Test") == name and (terminal == "absent" or event["Action"] == "pass"))]
                    if terminal == "skip":
                        events.append(dict(Package=PREFIX+"internal/book", Test=name, Action="skip"))
                    errors = validate(events, 0, packages)["errors"]
                    self.assertIn("required native/source test did not pass: internal/book/"+name, errors)

    def test_observation_pdf_must_pass(self):
        for name in ("TestObservationSourcePrivatePDF", "TestObservationSourcePrivatePDF/native-held-false",
                     "TestObservationSourcePrivatePDF/legacy-held-false", "TestObservationSourcePrivatePDF/native-held-true",
                     "TestObservationSourcePrivatePDF/legacy-held-true", "TestObservationSourcePrivatePDF/explicit-legacy-unbound"):
            for terminal in ("absent", "unfinished", "skip"):
                with self.subTest(test=name, terminal=terminal):
                    events, packages = self.complete()
                    events = [event for event in events if not (
                        event.get("Test") == name and (terminal == "absent" or event["Action"] == "pass"))]
                    if terminal == "skip":
                        events.append(dict(Package=PREFIX+"internal/book", Test=name, Action="skip"))
                    errors = validate(events, 0, packages)["errors"]
                    self.assertIn("required native/source test did not pass: internal/book/"+name, errors)

    def test_growth_and_dental_must_pass(self):
        for name in ("TestGrowthLogProductionLayout", "TestDentalPrivatePDF"):
            for terminal in ("absent", "unfinished", "skip"):
                with self.subTest(test=name, terminal=terminal):
                    events, packages = self.complete()
                    events = [event for event in events if not (
                        event.get("Test") == name and (terminal == "absent" or event["Action"] == "pass"))]
                    if terminal == "skip":
                        events.append(dict(Package=PREFIX+"internal/book", Test=name, Action="skip"))
                    errors = validate(events, 0, packages)["errors"]
                    self.assertIn("required native/source test did not pass: internal/book/"+name, errors)

    def test_fixed_daily_pdf_must_pass(self):
        name = "TestBook1FixedDailyPDF"
        for terminal in ("absent", "unfinished", "skip"):
            with self.subTest(terminal=terminal):
                events, packages = self.complete()
                events = [event for event in events if not (
                    event.get("Test") == name and (terminal == "absent" or event["Action"] == "pass"))]
                if terminal == "skip":
                    events.append(dict(Package=PREFIX+"internal/book", Test=name, Action="skip"))
                errors = validate(events, 0, packages)["errors"]
                self.assertIn("required native/source test did not pass: internal/book/"+name, errors)

    def test_returned_oral_root_and_children_must_pass(self):
        for name in ("TestOralReturnedReaderComponent", "TestOralReturnedReaderComponent/held=false",
                     "TestOralReturnedReaderComponent/held=true"):
            for terminal in ("absent", "unfinished", "skip"):
                with self.subTest(test=name, terminal=terminal):
                    events, packages = self.complete()
                    events = [event for event in events if not (
                        event.get("Test") == name and (terminal == "absent" or event["Action"] == "pass"))]
                    if terminal == "skip":
                        events.append(dict(Package=PREFIX+"internal/book", Test=name, Action="skip"))
                    errors = validate(events, 0, packages)["errors"]
                    self.assertIn("required native/source test did not pass: internal/book/"+name, errors)

    def test_growth_layout_roots_children_and_controls_must_pass(self):
        for name in ("TestGrowthRecordComponentBounds", "TestGrowthRecordComponentBounds/native-held-false",
                     "TestGrowthRecordComponentBounds/legacy-held-false", "TestGrowthRecordComponentBounds/native-held-true",
                     "TestGrowthRecordComponentBounds/legacy-held-true",
                     "TestGrowthRecordContinuation", "TestGrowthRecordContinuation/held-false",
                     "TestGrowthRecordContinuation/held-true", "TestGrowthRecordBlankContinuation",
                     "TestGrowthRecordBlankContinuation/complete", "TestGrowthRecordBlankContinuation/orphan",
                     "TestGrowthRecordBlankContinuation/partial", "TestGrowthRecordBlankContinuation/misaligned",
                     "TestGrowthRecordBlankContinuation/following-content", "TestGrowthRecordBlankContinuation/missing-header",
                     "TestGrowthRecordBlankContinuation/reordered-header", "TestGrowthRecordBlankContinuation/wrong-label"):
            for terminal in ("absent", "unfinished", "skip"):
                with self.subTest(test=name, terminal=terminal):
                    events, packages = self.complete()
                    events = [event for event in events if not (
                        event.get("Test") == name and (terminal == "absent" or event["Action"] == "pass"))]
                    if terminal == "skip":
                        events.append(dict(Package=PREFIX+"internal/book", Test=name, Action="skip"))
                    errors = validate(events, 0, packages)["errors"]
                    self.assertIn("required native/source test did not pass: internal/book/"+name, errors)

    def test_responsive_picture_must_pass(self):
        name = "TestResponsiveSourceNativePDF"
        for terminal in ("absent", "unfinished", "skip"):
            with self.subTest(terminal=terminal):
                events, packages = self.complete()
                events = [event for event in events if not (
                    event.get("Test") == name and (terminal == "absent" or event["Action"] == "pass"))]
                if terminal == "skip":
                    events.append(dict(Package=PREFIX+"internal/book", Test=name, Action="skip"))
                errors = validate(events, 0, packages)["errors"]
                self.assertIn("required native/source test did not pass: internal/book/"+name, errors)

    def test_expected_skips_require_named_reason(self):
        events, packages = self.complete()
        for (package, test), reason in EXPECTED_SKIPS.items():
            skip = dict(Package=package, Test=test, Action="skip")
            self.assertTrue(validate(events+[skip], 0, packages)["errors"])
            evidence = dict(Package=package, Test=test, Action="output", Output=reason)
            start = dict(Package=package, Test=test, Action="run")
            self.assertEqual(validate(events+[start, evidence, skip], 0, packages)["errors"], [])
        self.assertTrue(validate(events+[dict(Package=packages[0], Test="MissingTool", Action="skip")], 0, packages)["errors"])

    def test_no_test_package_is_separate(self):
        events, packages = self.complete()
        package = PREFIX+"cmd/example"
        events.extend([dict(Package=package, Action="start"), dict(Package=package, Action="output", Output="[no test files]"), dict(Package=package, Action="skip")])
        self.assertEqual(validate(events, 0, packages+[package])["errors"], [])


if __name__ == "__main__":
    unittest.main()
