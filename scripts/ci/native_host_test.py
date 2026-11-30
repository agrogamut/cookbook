import copy
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch
from capacity import BOUND_CI_DOCKERFILE, BOUND_LOCK
from native_host import DATASETS, FIXTURES, READER_HBA, READER_KEYS, cleanup_owned, cleanup_scratch, directory_identity, verify_fixture_container, verify_owned_postgres_for_cleanup, archive_source, fixture_environment, main, native_command, prepare_external, provision, remove_owned, require_unused_names, select_images, verify_images


def fixture_lines():
    lines = [key+'=postgres://ci_fixture:'+('b'*64)+'@127.0.0.1:5432/'+db+'?sslmode=disable' for key, db in FIXTURES.items()]
    return lines + ['BOOK_READER_ASSEMBLY_DSN=postgres://ci_book_reader:'+('a'*64)+'@127.0.0.1:5432/ci_reader?sslmode=disable',
                    'BOOK_READER_ASSEMBLY_DATABASE=ci_reader', 'BOOK_READER_ASSEMBLY_SYSTEM_ID=123456']


class LegacyBuilderTest(unittest.TestCase):
    def setUp(self):
        self.version = {'Client': {'Version': '29.2.1', 'ApiVersion': '1.52', 'Os': 'linux'},
                        'Server': {'Version': '29.2.1', 'ApiVersion': '1.52', 'Os': 'linux', 'Arch': 'amd64'}}
        self.help = 'Usage: docker build\n --cpu-period int\n --memory-swap bytes\n --force-rm\n'
        self.calls = []

    def runner(self, command, reports, name, timeout, env, **kwargs):
        self.calls.append((command, env))
        text = json.dumps(self.version) if command[1] == 'version' else self.help
        (reports/(name+'.log')).write_text(text)
        return 0

    def select(self, reports):
        expected = {'source_sha': 'a'*40, 'lock_sha256': 'b'*64, 'ci_dockerfile_sha256': 'c'*64, 'go_version': '1.26.10'}
        with patch('native_host.checked', side_effect=['pinned-builder', 'sha256:'+'1'*64, 'sha256:'+'2'*64]), \
                patch('native_host.verify_images', return_value='verified-image'):
            return select_images(None, expected, reports, 'fixture', {'DOCKER_BUILDKIT': '1'})

    def test_default_uses_single_measured_builder(self):
        with tempfile.TemporaryDirectory() as directory, patch('native_host.run', side_effect=self.runner):
            reports = Path(directory)
            self.assertEqual(self.select(reports), 'verified-image')
            builds = [call for call in self.calls if call[0][:2] == ['docker', 'build'] and '--help' not in call[0]]
            self.assertEqual(len(builds), 2)
            for command, _ in builds:
                self.assertIn('--memory=3g', command)
                self.assertIn('--memory-swap=3g', command)
                self.assertIn('--cpu-quota=200000', command)
            self.assertTrue(all(env['DOCKER_BUILDKIT'] == '0' for _, env in self.calls))
            receipt = json.loads((reports/'builder-contract.json').read_text())
            self.assertEqual(receipt['mode'], 'legacy')
            self.assertEqual(receipt['client'], self.version['Client'])
            self.assertEqual(receipt['server'], self.version['Server'])
            self.assertEqual(receipt['build_execution_verified'], False)

    def test_missing_capabilities_refuse_before_build(self):
        for failure in ('missing-server', 'wrong-platform', 'missing-flag', 'malformed-json'):
            with self.subTest(failure=failure), tempfile.TemporaryDirectory() as directory:
                self.setUp()
                if failure == 'missing-server':
                    del self.version['Server']
                elif failure == 'wrong-platform':
                    self.version['Server']['Os'] = 'windows'
                elif failure == 'missing-flag':
                    self.help = self.help.replace('--memory-swap', '--different')
                elif failure == 'malformed-json':
                    self.version = []
                with patch('native_host.run', side_effect=self.runner):
                    with self.assertRaisesRegex(RuntimeError, 'legacy builder'):
                        self.select(Path(directory))
                self.assertFalse(any(command[:2] == ['docker', 'build'] and '--help' not in command for command, _ in self.calls))

    def test_unreachable_daemon_or_missing_cli_does_not_fall_back(self):
        for failed_step in ('docker-version', 'legacy-build-help'):
            with self.subTest(failed_step=failed_step), tempfile.TemporaryDirectory() as directory:
                self.calls = []
                def failed(command, reports, name, timeout, env, **kwargs):
                    self.runner(command, reports, name, timeout, env)
                    return 127 if name == failed_step else 0
                with patch('native_host.run', side_effect=failed):
                    with self.assertRaisesRegex(RuntimeError, 'legacy builder'):
                        self.select(Path(directory))
                self.assertEqual(len(self.calls), 1 if failed_step == 'docker-version' else 2)

    def test_failed_build_stops_without_alternate_builder(self):
        with tempfile.TemporaryDirectory() as directory:
            def failed(command, reports, name, timeout, env, **kwargs):
                self.runner(command, reports, name, timeout, env)
                return 1 if name == 'runtime-build' else 0
            with patch('native_host.run', side_effect=failed):
                with self.assertRaisesRegex(RuntimeError, 'runtime-build failed'):
                    self.select(Path(directory))
            self.assertEqual(self.calls[-1][0][:2], ['docker', 'build'])
            self.assertEqual(len(self.calls), 3)
            self.assertTrue(all(env['DOCKER_BUILDKIT'] == '0' for _, env in self.calls))


class ExistingImageTest(unittest.TestCase):
    def setUp(self):
        self.expected = {'source_sha': 'a'*40, 'lock_sha256': 'b'*64, 'ci_dockerfile_sha256': 'c'*64, 'go_version': '1.26.10'}
        self.manifest = dict(self.expected, version=1, runtime_image='sha256:'+'1'*64, ci_image='sha256:'+'2'*64)
        labels = {'org.opencontainers.image.revision': self.expected['source_sha'], 'recipe.runtime.lock': self.expected['lock_sha256']}
        runtime = {'Id': self.manifest['runtime_image'], 'Os': 'linux', 'Architecture': 'amd64', 'Config': {'Labels': labels}, 'RootFS': {'Layers': ['sha256:'+'3'*64]}}
        ci = copy.deepcopy(runtime)
        ci['Id'] = self.manifest['ci_image']
        ci['Config']['Labels'].update({'recipe.ci.dockerfile': self.expected['ci_dockerfile_sha256'], 'recipe.go.version': self.expected['go_version']})
        ci['RootFS']['Layers'].append('sha256:'+'4'*64)
        self.images = [runtime, ci]

    def test_prepared_main_guards_real_pg_filesystem_without_provision_or_build(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name in ('pg', 'external', 'docker'):
                (root/name).mkdir()
            fixture = root/'fixture.env'
            fixture.write_text('\n'.join(fixture_lines()))
            fixture.chmod(0o600)
            manifest = root/'images.json'
            manifest.write_text(json.dumps(self.manifest))
            expected = dict(self.expected, lock_sha256=BOUND_LOCK, ci_dockerfile_sha256=BOUND_CI_DOCKERFILE)
            arguments = ['native_host.py', '--existing-images', str(manifest), '--work-dir', str(root/'run'),
                         '--fixture-env', str(fixture), '--pg-data-dir', str(root/'pg'),
                         '--external-data', str(root/'external'), '--fixture-container', 'a'*64, '--fixture-owner', 'owner', '--run-id', 'fixture']
            original_read = Path.read_text
            def read(path, *args, **kwargs):
                return 'MemAvailable: 16777216 kB\n' if path == Path('/proc/meminfo') else original_read(path, *args, **kwargs)
            def execute(command, reports, name, timeout, env, **kwargs):
                self.assertEqual(command[:3], ['docker', 'run', '--rm'])
                self.assertIn('--pull=never', command)
                self.assertIsNotNone(kwargs['guard'])
                (reports/'native-result.json').write_text(json.dumps({'command_exit': 0, 'errors': []}))
                return 0
            with patch.object(sys, 'argv', arguments), patch('pathlib.Path.read_text', read), \
                 patch('native_host.source_contract', return_value=expected), \
                 patch('native_host.checked', return_value=str(root/'docker')) as checked, \
                 patch('native_host.admission', return_value={}) as admit, \
                 patch('native_host.SpaceGuard'), patch('native_host.require_unused_names'), \
                 patch('native_host.select_images', return_value=self.manifest['ci_image']) as images, \
                 patch('native_host.archive_source'), patch('native_host.prepare_external'), patch('native_host.verify_fixture_container'), patch('native_host.cleanup_scratch'), \
                 patch('native_host.provision') as provision, patch('native_host.remove_owned') as remove, \
                 patch('native_host.run', side_effect=execute):
                self.assertEqual(main(), 0)
            provision.assert_not_called()
            self.assertEqual(images.call_args.args[0], self.manifest)
            self.assertEqual(admit.call_args.args[0]['pg'], root/'pg')
            self.assertEqual(checked.call_args_list[0].args[0][:2], ['docker', 'info'])
            remove.assert_called_once_with('recipe-native-run-fixture', 'fixture')

    def test_prepared_cancellation_records_cleanup_without_masking_exit(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name in ('pg', 'external', 'docker'):
                (root/name).mkdir()
            fixture = root/'fixture.env'
            fixture.write_text('\n'.join(fixture_lines()))
            fixture.chmod(0o600)
            manifest = root/'images.json'
            manifest.write_text(json.dumps(self.manifest))
            expected = dict(self.expected, lock_sha256=BOUND_LOCK, ci_dockerfile_sha256=BOUND_CI_DOCKERFILE)
            arguments = ['native_host.py', '--existing-images', str(manifest), '--work-dir', str(root/'run'),
                         '--fixture-env', str(fixture), '--pg-data-dir', str(root/'pg'),
                         '--external-data', str(root/'external'), '--fixture-container', 'a'*64,
                         '--fixture-owner', 'owner', '--run-id', 'fixture']
            original_read = Path.read_text
            def read(path, *args, **kwargs):
                return 'MemAvailable: 16777216 kB\n' if path == Path('/proc/meminfo') else original_read(path, *args, **kwargs)
            with patch.object(sys, 'argv', arguments), patch('pathlib.Path.read_text', read), \
                    patch('native_host.source_contract', return_value=expected), \
                    patch('native_host.checked', return_value=str(root/'docker')), \
                    patch('native_host.admission', return_value={}), patch('native_host.SpaceGuard'), \
                    patch('native_host.require_unused_names'), \
                    patch('native_host.select_images', return_value=self.manifest['ci_image']), \
                    patch('native_host.archive_source'), patch('native_host.prepare_external'), \
                    patch('native_host.verify_fixture_container'), \
                    patch('native_host.run', side_effect=SystemExit(143)), \
                    patch('native_host.cleanup_owned', return_value=['scratch: PermissionError']) as cleanup:
                with self.assertRaises(SystemExit) as result:
                    main()
            self.assertEqual(result.exception.code, 143)
            self.assertEqual(json.loads((root/'run/reports/cleanup.json').read_text())['errors'], ['scratch: PermissionError'])
            self.assertTrue(cleanup.call_args.args[3])
            self.assertTrue(fixture.exists())

    @patch('native_host.checked')
    def test_existing_container_refused_before_launch_or_cleanup(self, checked):
        checked.return_value = 'existing-container'
        with self.assertRaisesRegex(RuntimeError, 'refusing reuse'):
            require_unused_names(['recipe-native-run-fixture'])
        self.assertEqual(len(checked.call_args_list), 1)
        self.assertEqual(checked.call_args.args[0][:3], ['docker', 'container', 'ls'])

    @patch('native_host.run')
    @patch('native_host.checked')
    def test_existing_mode_never_builds(self, checked, run):
        checked.side_effect = [json.dumps(x) for x in self.images]
        self.assertEqual(select_images(self.manifest, self.expected, Path('/unused'), 'fixture', {}), self.manifest['ci_image'])
        run.assert_not_called()
        self.assertTrue(all(call.args[0][:3] == ['docker', 'image', 'inspect'] for call in checked.call_args_list))
        command = native_command(self.manifest['ci_image'], Path('/owned'), Path('/private/fixture.env'), 'fixture')
        self.assertEqual(command[-3:], [self.manifest['ci_image'], '-B', 'scripts/ci/native.py'])
        self.assertIn('--memory=3g', command)
        self.assertIn('--memory-swap=3g', command)
        self.assertIn('--pull=never', command)
        self.assertIn('/owned/source:/src:ro', command)
        self.assertIn('/owned/external:/src/data/external:ro', command)

    @patch('native_host.checked')
    def test_wrong_metadata_rejected_before_docker(self, checked):
        for key, bad in [('source_sha', 'd'*40), ('lock_sha256', 'd'*64), ('ci_dockerfile_sha256', 'd'*64), ('go_version', '1.0'), ('runtime_image', 'mutable:tag')]:
            with self.subTest(key=key):
                manifest = dict(self.manifest, **{key: bad})
                with self.assertRaises(ValueError):
                    verify_images(manifest, self.expected)
        checked.assert_not_called()

    def test_wrong_image_labels_layers_or_platform_rejected(self):
        for field in ('id', 'label', 'layer', 'platform'):
            images = copy.deepcopy(self.images)
            if field == 'id':
                images[1]['Id'] = 'sha256:'+'5'*64
            elif field == 'label':
                images[1]['Config']['Labels']['recipe.ci.dockerfile'] = 'wrong'
            elif field == 'layer':
                images[1]['RootFS']['Layers'][0] = 'sha256:'+'5'*64
            else:
                images[1]['Architecture'] = 'arm64'
            with self.subTest(field=field), patch('native_host.checked', side_effect=[json.dumps(x) for x in images]):
                with self.assertRaises(ValueError):
                    verify_images(self.manifest, self.expected)

    def test_private_fixture_contract(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory)/'fixture.env'
            lines = fixture_lines()
            path.write_text('\n'.join(lines)+'\n')
            path.chmod(0o600)
            self.assertEqual(set(fixture_environment(path)), set(FIXTURES) | READER_KEYS)
            good = '\n'.join(lines)
            for bad in ('\n'.join(lines[:2]), '\n'.join(lines+lines[:1]),
                        good.replace('127.0.0.1', 'remote.example'),
                        good.replace('sslmode=disable', 'sslmode=disable&host=remote.example'),
                        good.replace('ci_book_reader:', 'ci_fixture:'),
                        good.replace('ci_book_reader:'+('a'*64), 'ci_book_reader:'+('b'*64)),
                        good.replace('ci_fixture:'+('b'*64), 'ci_fixture:'+('c'*64), 1),
                        good.replace('BOOK_READER_ASSEMBLY_DATABASE=ci_reader', 'BOOK_READER_ASSEMBLY_DATABASE=ci_legacy'),
                        good.replace('BOOK_READER_ASSEMBLY_SYSTEM_ID=123456', 'BOOK_READER_ASSEMBLY_SYSTEM_ID=not-numeric'),
                        good.replace('@127.0.0.1:5432/ci_reader?sslmode=disable', '@127.0.0.1:5433/ci_reader?sslmode=disable')):
                path.write_text(bad)
                with self.assertRaises(ValueError):
                    fixture_environment(path)
            path.write_text('\n'.join(lines))
            path.chmod(0o644)
            with self.assertRaises(ValueError):
                fixture_environment(path)

    def test_archive_excludes_ignored_environment(self):
        previous = Path.cwd()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            checkout, output = root/'checkout', root/'output'
            checkout.mkdir()
            (output/'source').mkdir(parents=True)
            (output/'reports').mkdir()
            (checkout/'.gitignore').write_text('.env\n')
            (checkout/'.env').write_text('UNRELATED_PRIVATE_VALUE=not-copied\n')
            (checkout/'source.txt').write_text('exact source\n')
            try:
                os.chdir(checkout)
                env = dict(os.environ, GIT_CONFIG_NOSYSTEM='1', GIT_CONFIG_GLOBAL='/dev/null')
                for args in (['init', '-q'], ['add', '.gitignore', 'source.txt'], ['-c', 'user.name=Fixture', '-c', 'user.email=fixture@localhost', '-c', 'commit.gpgsign=false', 'commit', '-qm', 'test: archive fixture']):
                    subprocess.run(['git', *args], env=env, check=True, capture_output=True, timeout=10)
                sha = subprocess.check_output(['git', 'rev-parse', 'HEAD'], text=True, timeout=10).strip()
                archive_source(output, sha)
            finally:
                os.chdir(previous)
            receipt = json.loads((output/'reports/source-archive.json').read_text())
            self.assertEqual(set(receipt['entries']), {'.gitignore', 'source.txt'})
            self.assertFalse((output/'source/.env').exists())
            self.assertEqual((output/'source/source.txt').read_text(), 'exact source\n')

    @patch('native_host.urlopen')
    def test_retained_external_inputs_require_exact_checksums_without_download(self, download):
        for changed in (False, True):
            with self.subTest(changed=changed), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                (root/'source/data/external').mkdir(parents=True)
                (root/'reports').mkdir()
                (root/'retained').mkdir()
                lines = []
                for name in DATASETS:
                    data = name.encode()
                    (root/'retained'/name).write_bytes(data + (b'changed' if changed else b''))
                    lines.append(hashlib.sha256(data).hexdigest()+'  '+name)
                (root/'source/data/external/SHA256SUMS').write_text('\n'.join(lines)+'\n')
                if changed:
                    with self.assertRaisesRegex(ValueError, 'checksum mismatch'):
                        prepare_external(root, root/'retained')
                else:
                    prepare_external(root, root/'retained')
                    self.assertEqual(set(json.loads((root/'reports/external-fixtures.json').read_text())), set(DATASETS))
                download.assert_not_called()


class CleanupTest(unittest.TestCase):
    def test_new_fixture_data_uses_accounted_run_bind(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root/'reports').mkdir()
            responses = iter(['a'*64, 'ready', json.dumps({'5432/tcp': [{'HostIp': '127.0.0.1', 'HostPort': '34567'}]}), '123456', '', '', '', ''])
            def check(command, **kwargs):
                if command[:2] == ['docker', 'run']:
                    env_file = Path(command[command.index('--env-file')+1])
                    self.assertEqual(env_file.stat().st_mode & 0o777, 0o600)
                    self.assertRegex(env_file.read_text(), r'POSTGRES_PASSWORD=[0-9a-f]{64}\n')
                return next(responses)
            with patch('native_host.checked', side_effect=check) as checked:
                claim = {}
                result = provision(root, root/'reports', 'owned-name', 'owned-token', claim)
            command = checked.call_args_list[0].args[0]
            self.assertEqual(command[command.index('-v')+1], str(root/'pgdata')+':/var/lib/postgresql/data')
            self.assertTrue((root/'pgdata').is_dir())
            self.assertEqual(claim, {'id': 'a'*64, 'data_identity': directory_identity(root/'pgdata')})
            self.assertIn('--memory-swap=3g', command)
            self.assertFalse((root/'postgres.env').exists())
            self.assertEqual(result.stat().st_mode & 0o777, 0o600)
            self.assertEqual(set(fixture_environment(result)), set(FIXTURES) | READER_KEYS)

    def test_fixture_container_requires_matching_owner_mount_port_and_cluster(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            fixture = root/'fixture.env'
            fixture.write_text('\n'.join(fixture_lines())+'\n')
            fixture.chmod(0o600)
            values = fixture_environment(fixture)
            cid = 'a'*64
            image = 'sha256:'+'b'*64
            policy = root/'reader-hba.conf'
            policy.write_text(READER_HBA)
            policy.chmod(0o644)
            observed = {'Id': cid, 'Image': image, 'State': {'Running': True},
                        'Config': {'Labels': {'ao.session': 'owner'}},
                        'Mounts': [{'Destination': '/var/lib/postgresql/data', 'Source': str(root)},
                                   {'Destination': '/run/reader-hba.conf', 'Source': str(policy), 'RW': False}],
                        'NetworkSettings': {'Ports': {'5432/tcp': [{'HostIp': '127.0.0.1', 'HostPort': '5432'}]}}}
            with patch('native_host.checked', side_effect=[json.dumps(observed), image, '123456', '/run/reader-hba.conf', READER_HBA.strip(), '0', '0', 't']):
                verify_fixture_container(cid, 'ao.session', 'owner', root, values)
            for field in ('owner', 'mount', 'port', 'cluster', 'image', 'hba-mount', 'hba-path', 'hba-bytes', 'hba-parse', 'clients', 'hba-reload'):
                bad = copy.deepcopy(observed)
                cluster, expected_image = '123456', image
                hba_path, hba, parsed, clients, reloaded = '/run/reader-hba.conf', READER_HBA.strip(), '0', '0', 't'
                if field == 'owner':
                    bad['Config']['Labels']['ao.session'] = 'other'
                elif field == 'mount':
                    bad['Mounts'][0]['Source'] = str(root/'other')
                elif field == 'port':
                    bad['NetworkSettings']['Ports']['5432/tcp'][0]['HostIp'] = '0.0.0.0'
                elif field == 'cluster':
                    cluster = 'different'
                elif field == 'image':
                    expected_image = 'sha256:'+'c'*64
                elif field == 'hba-mount':
                    bad['Mounts'][1]['RW'] = True
                elif field == 'hba-path':
                    hba_path = '/different'
                elif field == 'hba-bytes':
                    hba = 'different'
                elif field == 'hba-parse':
                    parsed = '1'
                elif field == 'clients':
                    clients = '1'
                else:
                    reloaded = 'f'
                with self.subTest(field=field), patch('native_host.checked', side_effect=[json.dumps(bad), expected_image, cluster, hba_path, hba, parsed, clients, reloaded]):
                    with self.assertRaises(ValueError):
                        verify_fixture_container(cid, 'ao.session', 'owner', root, values)

    def test_scratch_helper_mounts_only_owned_scratch(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            scratch = root/'tmp'
            scratch.mkdir()
            with patch('native_host.require_unused_names'), patch('native_host.checked', side_effect=['{}', '']) as checked, patch('native_host.remove_owned') as remove:
                cleanup_scratch(root, 'sha256:'+'a'*64, 'fixture', directory_identity(scratch))
            self.assertFalse(scratch.exists())
            remove.assert_called_once_with('recipe-scratch-fixture', 'fixture')
            command = checked.call_args_list[1].args[0]
            self.assertIn('--network=none', command)
            self.assertIn('--memory=256m', command)
            self.assertIn('--memory-swap=256m', command)
            self.assertEqual(command.count('-v'), 1)
            self.assertIn(str(scratch)+':/scratch', command)
            self.assertEqual(command[-5:], ['/scratch', '-xdev', '-mindepth', '1', '-delete'])

    def test_scratch_helper_failure_keeps_data_and_removes_helper(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            scratch = root/'tmp'
            scratch.mkdir()
            (scratch/'retained').write_text('fixture')
            failure = subprocess.CalledProcessError(1, ['docker', 'run'])
            with patch('native_host.require_unused_names'), patch('native_host.checked', side_effect=['{}', failure]), patch('native_host.remove_owned') as remove:
                with self.assertRaises(subprocess.CalledProcessError):
                    cleanup_scratch(root, 'sha256:'+'a'*64, 'fixture', directory_identity(scratch))
            self.assertEqual((scratch/'retained').read_text(), 'fixture')
            remove.assert_called_once_with('recipe-scratch-fixture', 'fixture')

    def test_scratch_helper_refuses_running_container_or_substituted_path(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root/'tmp').mkdir()
            with patch('native_host.require_unused_names', side_effect=RuntimeError('still running')), patch('native_host.checked') as checked:
                with self.assertRaises(RuntimeError):
                    cleanup_scratch(root, 'sha256:'+'a'*64, 'fixture', directory_identity(root/'tmp'))
                checked.assert_not_called()
            (root/'tmp').rmdir()
            (root/'tmp').symlink_to(root)
            with patch('native_host.checked') as checked:
                with self.assertRaises(ValueError):
                    cleanup_scratch(root, 'sha256:'+'a'*64, 'fixture', (0, 0))
                checked.assert_not_called()

    def test_scratch_helper_refuses_directory_inode_replacement(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            scratch = root/'tmp'
            scratch.mkdir()
            expected = directory_identity(scratch)
            scratch.rename(root/'original')
            scratch.mkdir()
            with patch('native_host.checked') as checked:
                with self.assertRaises(ValueError):
                    cleanup_scratch(root, 'sha256:'+'a'*64, 'fixture', expected)
                checked.assert_not_called()

    def test_cleanup_failure_retains_prepared_fixture_and_reports_scratch(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root/'tmp').mkdir()
            with patch('native_host.remove_owned') as remove, patch('native_host.require_unused_names'), \
                    patch('native_host.cleanup_scratch', side_effect=PermissionError):
                failures = cleanup_owned(root, 'sha256:'+'a'*64, 'fixture', True, 'external-pg', directory_identity(root/'tmp'), {})
            self.assertEqual(failures, ['scratch: PermissionError'])
            remove.assert_called_once_with('recipe-native-run-fixture', 'fixture')

    def test_cleanup_refuses_scratch_and_fixture_if_native_container_remains(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root/'tmp').mkdir()
            with patch('native_host.remove_owned', side_effect=RuntimeError), \
                    patch('native_host.cleanup_scratch') as scratch:
                failures = cleanup_owned(root, 'sha256:'+'a'*64, 'fixture', False, 'owned-pg', directory_identity(root/'tmp'), {})
            self.assertEqual(failures, ['native container: RuntimeError'])
            scratch.assert_not_called()

    def test_hosted_postgres_cleanup_requires_exact_owner_mount_and_no_clients(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root/'pgdata').mkdir()
            cid = 'a'*64
            observed = {'Id': cid, 'Config': {'Labels': {'recipe.ci.run': 'fixture'}},
                        'State': {'Running': True},
                        'Mounts': [{'Destination': '/var/lib/postgresql/data', 'Source': str(root/'pgdata')}]}
            with patch('native_host.checked', side_effect=[cid[:12], json.dumps(observed), '0']):
                self.assertEqual(verify_owned_postgres_for_cleanup('owned-pg', root, 'fixture', {'id': cid, 'data_identity': directory_identity(root/'pgdata')}), cid)
            for kind in ('owner', 'mount', 'clients', 'missing', 'container'):
                bad = copy.deepcopy(observed)
                clients, found = '0', cid[:12]
                if kind == 'owner':
                    bad['Config']['Labels']['recipe.ci.run'] = 'other'
                elif kind == 'mount':
                    bad['Mounts'][0]['Source'] = str(root/'other')
                elif kind == 'clients':
                    clients = '1'
                elif kind == 'container':
                    bad['Id'] = 'b'*64
                    found = 'b'*12
                else:
                    found = ''
                with self.subTest(kind=kind), patch('native_host.checked', side_effect=[found, json.dumps(bad), clients]):
                    with self.assertRaises(ValueError):
                        verify_owned_postgres_for_cleanup('owned-pg', root, 'fixture', {'id': cid, 'data_identity': directory_identity(root/'pgdata')})

    def test_hosted_postgres_cleanup_refuses_replaced_data_inode(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            data = root/'pgdata'
            data.mkdir()
            cid = 'a'*64
            claim = {'id': cid, 'data_identity': directory_identity(data)}
            data.rename(root/'original')
            data.mkdir()
            observed = {'Id': cid, 'Config': {'Labels': {'recipe.ci.run': 'fixture'}},
                        'State': {'Running': False},
                        'Mounts': [{'Destination': '/var/lib/postgresql/data', 'Source': str(data)}]}
            with patch('native_host.checked', side_effect=[cid[:12], json.dumps(observed)]):
                with self.assertRaises(ValueError):
                    verify_owned_postgres_for_cleanup('owned-pg', root, 'fixture', claim)

    def test_hosted_cleanup_removes_only_verified_owned_data(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root/'tmp').mkdir()
            claim = {'id': 'a'*64, 'data_identity': (1, 2)}
            with patch('native_host.remove_owned') as remove, patch('native_host.require_unused_names'), \
                    patch('native_host.verify_owned_postgres_for_cleanup', return_value=claim['id']), \
                    patch('native_host.directory_identity', return_value=(1, 2)), patch('native_host.checked', return_value=''), \
                    patch('native_host.cleanup_mount') as mount, patch('native_host.cleanup_scratch') as scratch:
                failures = cleanup_owned(root, 'sha256:'+'a'*64, 'fixture', False, 'owned-pg', (3, 4), claim)
            self.assertEqual(failures, [])
            remove.assert_called_once_with('recipe-native-run-fixture', 'fixture')
            mount.assert_called_once_with(root, 'sha256:'+'a'*64, 'fixture', 'pgdata', claim['data_identity'])
            scratch.assert_called_once_with(root, 'sha256:'+'a'*64, 'fixture', (3, 4))

    @patch('native_host.checked')
    def test_absent_or_matching_container_only(self, checked):
        checked.return_value = ''
        remove_owned('recipe-pg-12-1', '12-1')
        self.assertEqual(checked.call_count, 1)
        checked.reset_mock()
        checked.side_effect = ['container-id', '12-1', 'container-id']
        remove_owned('recipe-pg-12-1', '12-1')
        self.assertEqual(checked.call_args.args[0], ['docker', 'rm', '-f', '-v', 'container-id'])

    @patch('native_host.checked', side_effect=['container-id', 'another-run'])
    def test_wrong_owner_is_retained(self, checked):
        with self.assertRaisesRegex(RuntimeError, 'ownership changed'):
            remove_owned('recipe-pg-12-1', '12-1')
        self.assertEqual(checked.call_count, 2)


if __name__ == '__main__':
    unittest.main()
