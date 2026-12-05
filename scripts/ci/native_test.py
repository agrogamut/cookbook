import hashlib
import json
import os
from pathlib import Path
import tempfile
import sys
import unittest
from unittest.mock import patch

import native
from check import environment, run as run_child


class NativeCommandTest(unittest.TestCase):
    def invoke(self, fixture_exit=0, full_exit=0, complete_events=True, actual_child=False, stdout_extra='', fixture_build_exit=0, fixture_identity_change=False):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            reports = root/'reports'
            reports.mkdir()
            lock = root/'runtime.lock'
            lock.write_bytes(b'lock fixture\n')
            calls = []
            directories = []
            make_tempdir = tempfile.mkdtemp
            env = environment({'PATH': '/usr/bin', 'TEST_DATABASE_URL': 'fixture',
                               'CASE_SOURCE_TEST_DATABASE_URL': 'fixture', 'PORTAL_TEST_DATABASE_URL': 'fixture',
                               'BOOK_READER_ADMIN_DSN': 'fixture', 'BOOK_READER_ASSEMBLY_DSN': 'fixture',
                               'BOOK_READER_ASSEMBLY_DATABASE': 'ci_reader', 'BOOK_READER_ASSEMBLY_SYSTEM_ID': '123',
                               'BOOK_READER_EVIDENCE_DIR': '/caller-reader',
                               'BOOK_COMPACT_LEGACY_PDF': '0', 'BOOK_COMPACT_LEGACY_OUTPUT': '/caller-legacy',
                               'BOOK_RECORDED_GROWTH_PLAN_PDF': '0', 'BOOK_RECORDED_GROWTH_PLAN_OUTPUT': '/caller-growth-plan',
                               'BOOK_SOURCE_PICTURE_NATIVE': '1', 'BOOK_SOURCE_PICTURE_EVIDENCE': '/caller-picture',
                               'BOOK_SOURCE_PICTURE_FIXTURE': '/caller-fixture.json'})

            def path(value):
                if value == '/reports':
                    return reports
                if value in ('/usr/local/share/pdf-runtime.lock', 'docker/pdf-runtime.lock'):
                    return lock
                self.fail('unexpected path: '+value)

            def output(command, **kwargs):
                if command == ['go', 'version']:
                    return 'go version go1.26.10 linux/amd64'
                if command == ['python3', '-B', 'docker/pdf_runtime_lock_test.py', '--get', 'GO_VERSION']:
                    return '1.26.10'
                if command == ['go', 'list', './...']:
                    return 'example/package\n'
                return 'version fixture'

            def run(command, destination, name, timeout, values, **kwargs):
                calls.append((command, name, timeout, dict(values), kwargs))
                self.assertEqual(destination, reports)
                if name == 'fixtures-build':
                    self.assertNotIn('BOOK_COMPACT_LEGACY_PDF', values)
                    self.assertNotIn('BOOK_COMPACT_LEGACY_OUTPUT', values)
                    self.assertNotIn('BOOK_READER_ASSEMBLY_DB', values)
                    self.assertNotIn('BOOK_ORAL_COMPONENT_PDF', values)
                    self.assertNotIn('BOOK_HELD_INDICES_PDF', values)
                    self.assertNotIn('BOOK_SLEEP_PDF', values)
                    self.assertNotIn('BOOK_PARENT_DOCX_BOUNDARY_PDF', values)
                    self.assertNotIn('BOOK_OBSERVATION_PDF', values)
                    self.assertNotIn('BOOK_GROWTH_LOG_LAYOUT', values)
                    self.assertNotIn('BOOK_DENTAL_PDF', values)
                    self.assertNotIn('BOOK_FIXED_DAILY_PDF', values)
                    self.assertNotIn('BOOK_FIXED_DAILY_PDF_DIR', values)
                    self.assertNotIn('BOOK_RECORDED_GROWTH_PLAN_PDF', values)
                    self.assertNotIn('BOOK_RECORDED_GROWTH_PLAN_OUTPUT', values)
                    self.assertNotIn('BOOK_ORAL_RETURNED_COMPONENT', values)
                    self.assertNotIn('BOOK_ORAL_COMPONENT_DIR', values)
                    self.assertNotIn('BOOK_GROWTH_LAYOUT_PDF', values)
                    self.assertNotIn('BOOK_GROWTH_LAYOUT_OUTPUT', values)
                    self.assertNotIn('BOOK_GROWTH_BASELINE_HTML', values)
                    self.assertNotIn('BOOK_SOURCE_PICTURE_NATIVE', values)
                    self.assertNotIn('BOOK_SOURCE_PICTURE_EVIDENCE', values)
                    self.assertNotIn('BOOK_SOURCE_PICTURE_FIXTURE', values)
                    for key in native.FIXTURE_KEYS:
                        self.assertNotIn(key, values)
                    self.assertEqual(kwargs, {})
                    if fixture_build_exit == 0:
                        Path(command[3]).write_bytes(b'fixture executable')
                        os.chmod(command[3], 0o700)
                    return fixture_build_exit
                if name == 'fixtures':
                    self.assertNotIn('BOOK_COMPACT_LEGACY_PDF', values)
                    self.assertNotIn('BOOK_COMPACT_LEGACY_OUTPUT', values)
                    self.assertNotIn('BOOK_READER_ASSEMBLY_DB', values)
                    self.assertNotIn('BOOK_ORAL_COMPONENT_PDF', values)
                    self.assertNotIn('BOOK_HELD_INDICES_PDF', values)
                    self.assertNotIn('BOOK_SLEEP_PDF', values)
                    self.assertNotIn('BOOK_PARENT_DOCX_BOUNDARY_PDF', values)
                    self.assertNotIn('BOOK_OBSERVATION_PDF', values)
                    self.assertNotIn('BOOK_GROWTH_LOG_LAYOUT', values)
                    self.assertNotIn('BOOK_DENTAL_PDF', values)
                    self.assertNotIn('BOOK_FIXED_DAILY_PDF', values)
                    self.assertNotIn('BOOK_FIXED_DAILY_PDF_DIR', values)
                    self.assertNotIn('BOOK_RECORDED_GROWTH_PLAN_PDF', values)
                    self.assertNotIn('BOOK_RECORDED_GROWTH_PLAN_OUTPUT', values)
                    self.assertNotIn('BOOK_ORAL_RETURNED_COMPONENT', values)
                    self.assertNotIn('BOOK_ORAL_COMPONENT_DIR', values)
                    self.assertNotIn('BOOK_GROWTH_LAYOUT_PDF', values)
                    self.assertNotIn('BOOK_GROWTH_LAYOUT_OUTPUT', values)
                    self.assertNotIn('BOOK_GROWTH_BASELINE_HTML', values)
                    self.assertNotIn('BOOK_SOURCE_PICTURE_NATIVE', values)
                    self.assertNotIn('BOOK_SOURCE_PICTURE_EVIDENCE', values)
                    self.assertNotIn('BOOK_SOURCE_PICTURE_FIXTURE', values)
                    self.assertEqual(kwargs, {})
                    if fixture_identity_change:
                        Path(command[0]).write_bytes(b'changed fixture executable')
                    return fixture_exit
                self.assertEqual(name, 'native-full')
                self.assertEqual(values['BOOK_ORAL_RETURNED_COMPONENT'], '1')
                oral_dir = Path(values['BOOK_ORAL_COMPONENT_DIR'])
                self.assertEqual(oral_dir, directories[1])
                self.assertNotEqual(oral_dir, Path(calls[0][0][3]).parent)
                self.assertTrue(oral_dir.is_dir())
                self.assertFalse(oral_dir.is_symlink())
                self.assertEqual(oral_dir.stat().st_mode & 0o777, 0o700)
                self.assertEqual((oral_dir.stat().st_uid, oral_dir.stat().st_gid), (os.getuid(), os.getgid()))
                self.assertEqual(list(oral_dir.iterdir()), [])
                self.assertEqual(values['BOOK_GROWTH_LAYOUT_PDF'], '1')
                growth_dir = Path(values['BOOK_GROWTH_LAYOUT_OUTPUT'])
                self.assertEqual(growth_dir, directories[2])
                self.assertNotIn(growth_dir, directories[:2])
                self.assertTrue(growth_dir.is_dir())
                self.assertFalse(growth_dir.is_symlink())
                self.assertEqual(growth_dir.stat().st_mode & 0o777, 0o700)
                self.assertEqual((growth_dir.stat().st_uid, growth_dir.stat().st_gid), (os.getuid(), os.getgid()))
                self.assertEqual(list(growth_dir.iterdir()), [])
                self.assertNotIn('BOOK_GROWTH_BASELINE_HTML', values)
                self.assertEqual(values['BOOK_SOURCE_PICTURE_NATIVE'], '1')
                picture_dir = Path(values['BOOK_SOURCE_PICTURE_EVIDENCE'])
                self.assertEqual(picture_dir, directories[3])
                self.assertNotIn(picture_dir, directories[:3])
                self.assertTrue(picture_dir.is_dir())
                self.assertFalse(picture_dir.is_symlink())
                self.assertEqual(picture_dir.stat().st_mode & 0o777, 0o700)
                self.assertEqual((picture_dir.stat().st_uid, picture_dir.stat().st_gid), (os.getuid(), os.getgid()))
                self.assertEqual(list(picture_dir.iterdir()), [])
                self.assertNotIn('BOOK_SOURCE_PICTURE_FIXTURE', values)
                self.assertEqual(values['BOOK_COMPACT_LEGACY_PDF'], '1')
                legacy_dir = Path(values['BOOK_COMPACT_LEGACY_OUTPUT'])
                self.assertEqual(legacy_dir, directories[4])
                self.assertNotIn(legacy_dir, directories[:4])
                self.assertTrue(legacy_dir.is_dir())
                self.assertFalse(legacy_dir.is_symlink())
                self.assertEqual(legacy_dir.stat().st_mode & 0o777, 0o700)
                self.assertEqual((legacy_dir.stat().st_uid, legacy_dir.stat().st_gid), (os.getuid(), os.getgid()))
                self.assertEqual(list(legacy_dir.iterdir()), [])
                self.assertEqual(values['BOOK_READER_EVIDENCE_DIR'], '/reports/reader')
                self.assertEqual(values['BOOK_RECORDED_GROWTH_PLAN_PDF'], '1')
                plan_dir = Path(values['BOOK_RECORDED_GROWTH_PLAN_OUTPUT'])
                self.assertEqual(plan_dir, directories[5])
                self.assertNotIn(plan_dir, directories[:5])
                self.assertTrue(plan_dir.is_dir())
                self.assertFalse(plan_dir.is_symlink())
                self.assertEqual(plan_dir.stat().st_mode & 0o777, 0o700)
                self.assertEqual((plan_dir.stat().st_uid, plan_dir.stat().st_gid), (os.getuid(), os.getgid()))
                self.assertEqual(list(plan_dir.iterdir()), [])
                self.assertEqual(kwargs, {'stderr_path': reports/'native-full.stderr.log'})
                output = json.dumps({'Action': 'pass', 'Package': 'example/package'})+'\n'+stdout_extra
                if actual_child:
                    script = 'import os; os.write(1, '+repr(output.encode())+'); os.write(2, b"go: downloading example/module v1.0.0\\n"); raise SystemExit('+str(full_exit)+')'
                    return run_child([sys.executable, '-c', script], reports, name, 5, values, **kwargs)
                (reports/'native-full.log').write_text(output)
                kwargs['stderr_path'].write_text('go: downloading example/module v1.0.0\n')
                return full_exit

            validator = native.validate
            if complete_events:
                validator = lambda events, code, packages: {'errors': []}
            def private_dir(*, prefix, dir):
                self.assertEqual(dir, '/work' if prefix == 'recorded-growth-plan-' else '/work/tmp')
                if prefix in ('responsive-picture-', 'compact-legacy-', 'recorded-growth-plan-'):
                    self.assertEqual(env['BOOK_GROWTH_LAYOUT_PDF'], '1')
                    self.assertEqual(Path(env['BOOK_GROWTH_LAYOUT_OUTPUT']), directories[2])
                else:
                    self.assertNotIn('BOOK_GROWTH_LAYOUT_PDF', env)
                    self.assertNotIn('BOOK_GROWTH_LAYOUT_OUTPUT', env)
                if prefix in ('compact-legacy-', 'recorded-growth-plan-'):
                    self.assertEqual(env['BOOK_SOURCE_PICTURE_NATIVE'], '1')
                    self.assertEqual(Path(env['BOOK_SOURCE_PICTURE_EVIDENCE']), directories[3])
                else:
                    self.assertNotIn('BOOK_SOURCE_PICTURE_NATIVE', env)
                    self.assertNotIn('BOOK_SOURCE_PICTURE_EVIDENCE', env)
                if prefix == 'recorded-growth-plan-':
                    self.assertEqual(env['BOOK_RECORDED_GROWTH_PLAN_PDF'], '1')
                    self.assertEqual(env['BOOK_COMPACT_LEGACY_PDF'], '1')
                    self.assertEqual(Path(env['BOOK_COMPACT_LEGACY_OUTPUT']), directories[4])
                else:
                    self.assertNotIn('BOOK_RECORDED_GROWTH_PLAN_PDF', env)
                    self.assertNotIn('BOOK_COMPACT_LEGACY_PDF', env)
                    self.assertNotIn('BOOK_COMPACT_LEGACY_OUTPUT', env)
                self.assertNotIn('BOOK_RECORDED_GROWTH_PLAN_OUTPUT', env)
                self.assertNotIn('BOOK_SOURCE_PICTURE_FIXTURE', env)
                self.assertEqual(prefix, ('fixture-build-', 'oral-returned-', 'growth-layout-', 'responsive-picture-', 'compact-legacy-', 'recorded-growth-plan-')[len(directories)])
                self.assertEqual([call[1] for call in calls], [] if not directories else ['fixtures-build', 'fixtures'])
                directory = make_tempdir(prefix=prefix, dir=root)
                directories.append(Path(directory))
                return directory
            with patch('native.Path', side_effect=path), patch('native.environment', return_value=env), \
                    patch('native.shutil.which', return_value='/tool'), patch('native.shutil.copyfile'), \
                    patch('native.subprocess.check_output', side_effect=output), patch('native.run', side_effect=run), \
                    patch('native.tempfile.mkdtemp', side_effect=private_dir), \
                    patch('native.validate', wraps=validator) as validate:
                try:
                    result = native.main()
                finally:
                    if fixture_identity_change:
                        self.assertEqual(len(directories), 1)
            self.assertEqual(len(directories), 1 if fixture_build_exit or fixture_exit else 6)
            receipt = reports/'native-result.json'
            return result, calls, validate.call_args, json.loads(receipt.read_text()) if receipt.exists() else None

    def test_full_command_serializes_packages_with_inherited_parallel_flags(self):
        result, calls, validation, receipt = self.invoke()
        self.assertEqual(result, 0)
        self.assertEqual(len(calls), 3)
        self.assertEqual(calls[0][0][:3], ['go', 'build', '-o'])
        self.assertEqual(calls[0][0][4:], ['./scripts/ci/fixtures'])
        self.assertEqual(calls[0][1:3], ('fixtures-build', 300))
        self.assertEqual(calls[1][:3], ([calls[0][0][3]], 'fixtures', 690))
        command, name, timeout, env, kwargs = calls[2]
        self.assertEqual(command, ['go', 'test', '-p=1', '-json', '-count=1', '-timeout=45m', './...'])
        self.assertEqual((name, timeout), ('native-full', 3300))
        self.assertEqual((env['GOFLAGS'], env['GOMAXPROCS']), ('-p=2', '2'))
        self.assertEqual((env['BOOKDOCX_INTEGRATION'], env['BOOK_READER_NATIVE'], env['CGO_ENABLED']), ('1', '1', '0'))
        self.assertEqual(env['BOOK_READER_ASSEMBLY_DB'], '1')
        self.assertEqual(env['BOOK_ORAL_COMPONENT_PDF'], '1')
        self.assertEqual(env['BOOK_HELD_INDICES_PDF'], '1')
        self.assertEqual(env['BOOK_SLEEP_PDF'], '1')
        self.assertEqual(env['BOOK_PARENT_DOCX_BOUNDARY_PDF'], '1')
        self.assertEqual(env['BOOK_OBSERVATION_PDF'], '1')
        self.assertEqual(env['BOOK_GROWTH_LOG_LAYOUT'], '1')
        self.assertEqual(env['BOOK_DENTAL_PDF'], '1')
        self.assertEqual(env['BOOK_FIXED_DAILY_PDF'], '1')
        self.assertEqual(env['BOOK_RECORDED_GROWTH_PLAN_PDF'], '1')
        self.assertIn('BOOK_RECORDED_GROWTH_PLAN_OUTPUT', env)
        self.assertEqual(env['BOOK_ORAL_RETURNED_COMPONENT'], '1')
        self.assertEqual(env['BOOK_GROWTH_LAYOUT_PDF'], '1')
        self.assertNotIn('BOOK_GROWTH_BASELINE_HTML', env)
        self.assertEqual(env['BOOK_SOURCE_PICTURE_NATIVE'], '1')
        self.assertEqual(env['BOOK_COMPACT_LEGACY_PDF'], '1')
        self.assertNotIn('BOOK_SOURCE_PICTURE_FIXTURE', env)
        self.assertEqual(env['BOOK_READER_EVIDENCE_DIR'], '/reports/reader')
        self.assertNotIn('BOOK_GROWTH_LOG_EVIDENCE', env)
        self.assertNotIn('BOOK_DENTAL_PDF_DIR', env)
        self.assertNotIn('BOOK_FIXED_DAILY_PDF_DIR', env)
        self.assertNotIn('BOOK_READER_ADMIN_DSN', env)
        self.assertEqual(validation.args[1:], (0, ['example/package']))
        self.assertEqual(receipt['errors'], [])

    def test_actual_child_diagnostics_do_not_enter_json_stream(self):
        result, calls, validation, receipt = self.invoke(actual_child=True)
        self.assertEqual(result, 0)
        self.assertEqual(receipt['errors'], [])
        self.assertEqual(validation.args[0], [{'Action': 'pass', 'Package': 'example/package'}])

    def test_actual_child_unknown_stdout_is_rejected(self):
        result, calls, validation, receipt = self.invoke(actual_child=True, stdout_extra='unexpected stdout\n')
        self.assertEqual(result, 1)
        self.assertIn('non-JSON command output retained in native-full.log', receipt['errors'])

    def test_fixture_failure_prevents_full_command(self):
        result, calls, validation, receipt = self.invoke(fixture_exit=7)
        self.assertEqual(result, 1)
        self.assertEqual(len(calls), 2)
        self.assertEqual(calls[1][:3], ([calls[0][0][3]], 'fixtures', 690))
        self.assertIsNone(validation)
        self.assertIsNone(receipt)

    def test_missing_pdfimages_prevents_bootstrap(self):
        with patch('native.environment', return_value={'PATH': '/usr/bin'}), \
                patch('native.shutil.which', side_effect=lambda name, **kwargs: None if name == 'pdfimages' else '/tool'), \
                patch('native.tempfile.mkdtemp') as allocate, patch('native.run') as run:
            with self.assertRaisesRegex(RuntimeError, 'missing native prerequisite: pdfimages'):
                native.main()
            allocate.assert_not_called()
            run.assert_not_called()

    def test_missing_pdftocairo_prevents_bootstrap(self):
        with patch('native.environment', return_value={'PATH': '/usr/bin'}), \
                patch('native.shutil.which', side_effect=lambda name, **kwargs: None if name == 'pdftocairo' else '/tool'), \
                patch('native.run') as run:
            with self.assertRaisesRegex(RuntimeError, 'missing native prerequisite: pdftocairo'):
                native.main()
            run.assert_not_called()

    def test_changed_fixture_binary_prevents_output_directories(self):
        with self.assertRaisesRegex(ValueError, 'fixture binary changed during execution'):
            self.invoke(fixture_identity_change=True)

    def test_fixture_build_failure_prevents_fixture_and_full_command(self):
        result, calls, validation, receipt = self.invoke(fixture_build_exit=7)
        self.assertEqual(result, 1)
        self.assertEqual(len(calls), 1)
        self.assertEqual(calls[0][0][:3], ['go', 'build', '-o'])
        self.assertEqual(calls[0][1:3], ('fixtures-build', 300))
        self.assertIsNone(validation)
        self.assertIsNone(receipt)

    def test_full_failure_reaches_event_validation(self):
        result, calls, validation, receipt = self.invoke(full_exit=7, complete_events=False, actual_child=True)
        self.assertEqual(result, 1)
        self.assertEqual(len(calls), 3)
        self.assertEqual(validation.args[1], 7)
        self.assertIn('whole command exit: 7', receipt['errors'])

    def test_zero_exit_without_required_native_events_is_rejected(self):
        result, calls, validation, receipt = self.invoke(complete_events=False)
        self.assertEqual(result, 1)
        self.assertEqual(len(calls), 3)
        self.assertEqual(validation.args[1], 0)
        self.assertTrue(any(error.startswith('required native/source test did not pass:') for error in receipt['errors']))

    def test_fixture_deadline_includes_bounded_cleanup_margin(self):
        self.assertGreaterEqual(native.FIXTURE_TIMEOUT, 600 + 15 + 60 + 15)
        self.assertLess(native.FIXTURE_TIMEOUT, 3600)

    def test_fixture_binary_identity_rejects_symlink_and_non_executable(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            target = root/'target'
            target.write_bytes(b'fixture executable')
            link = root/'link'
            link.symlink_to(target)
            with self.assertRaises(ValueError):
                native.fixture_binary_identity(str(link))
            with self.assertRaises(ValueError):
                native.fixture_binary_identity(str(target))
            target.chmod(0o700)
            identity = native.fixture_binary_identity(str(target))
            self.assertEqual(identity['sha256'], hashlib.sha256(target.read_bytes()).hexdigest())

    def test_supervisor_allows_cleanup_after_inner_deadline(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            marker = root/'cleanup'
            script = (
                'import pathlib, signal, sys, time\n'
                'def timeout(signum, frame): raise TimeoutError()\n'
                'signal.signal(signal.SIGALRM, timeout)\n'
                'signal.setitimer(signal.ITIMER_REAL, 0.2)\n'
                'try:\n'
                '    time.sleep(10)\n'
                'except TimeoutError:\n'
                '    pass\n'
                'finally:\n'
                '    time.sleep(0.2)\n'
                '    pathlib.Path(sys.argv[1]).write_text("cleaned")\n'
            )
            code = run_child([sys.executable, '-c', script, str(marker)], root, 'fixture-cleanup', 5,
                             env={'PATH': '/usr/bin'})
            self.assertEqual(code, 0)
            self.assertEqual(marker.read_text(), 'cleaned')


if __name__ == '__main__':
    unittest.main()
