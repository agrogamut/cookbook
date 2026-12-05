import hashlib
import json
import os
from pathlib import Path
import shutil
import stat
import subprocess
import sys
import tempfile
from check import environment, run
from events import validate

FIXTURE_TIMEOUT = 690
FIXTURE_KEYS = ('TEST_DATABASE_URL', 'CASE_SOURCE_TEST_DATABASE_URL', 'PORTAL_TEST_DATABASE_URL',
                'BOOK_READER_ADMIN_DSN', 'BOOK_READER_ASSEMBLY_DSN',
                'BOOK_READER_ASSEMBLY_DATABASE', 'BOOK_READER_ASSEMBLY_SYSTEM_ID')


def fixture_binary_identity(path):
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    except OSError as error:
        raise ValueError('fixture binary cannot be opened safely') from error
    with os.fdopen(fd, 'rb') as binary:
        info = os.fstat(binary.fileno())
        if not stat.S_ISREG(info.st_mode) or not info.st_mode & 0o111:
            raise ValueError('fixture binary is not a regular executable')
        digest = hashlib.sha256()
        for chunk in iter(lambda: binary.read(1024*1024), b''):
            digest.update(chunk)
    current = os.lstat(path)
    if not stat.S_ISREG(current.st_mode) or (current.st_dev, current.st_ino) != (info.st_dev, info.st_ino):
        raise ValueError('fixture binary identity changed')
    return {'device': info.st_dev, 'inode': info.st_ino, 'sha256': digest.hexdigest()}


def main():
    reports = Path('/reports')
    env = environment(os.environ)
    for name in ('go', 'git', 'chromium', 'libreoffice', 'qpdf', 'pdftotext', 'pdftocairo', 'pdftohtml', 'pdftoppm', 'pdfimages', 'pdffonts', 'pdfinfo', 'fc-match', 'fc-scan', 'prlimit', 'fish'):
        if shutil.which(name, path=env['PATH']) is None:
            raise RuntimeError('missing native prerequisite: '+name)
    for name in ('TEST_DATABASE_URL', 'CASE_SOURCE_TEST_DATABASE_URL', 'PORTAL_TEST_DATABASE_URL',
                 'BOOK_READER_ADMIN_DSN', 'BOOK_READER_ASSEMBLY_DSN',
                 'BOOK_READER_ASSEMBLY_DATABASE', 'BOOK_READER_ASSEMBLY_SYSTEM_ID'):
        if not env.get(name):
            raise RuntimeError('missing database fixture: '+name)
    env.update(BOOKDOCX_INTEGRATION='1', BOOK_READER_NATIVE='1', BOOKDOCX_ARTIFACT_DIR='/reports/docx', BOOK_READER_EVIDENCE_DIR='/reports/reader', CHROMIUM_NO_SANDBOX='1', CGO_ENABLED='0')
    versions = {}
    for command in (['go', 'version'], ['git', '--version'], ['chromium', '--version'], ['libreoffice', '--headless', '--version'], ['qpdf', '--version'], ['fish', '--version']):
        versions[command[0]] = subprocess.check_output(command, env=env, text=True, stderr=subprocess.STDOUT, timeout=30).strip()
    expected_go = subprocess.check_output(['python3', '-B', 'docker/pdf_runtime_lock_test.py', '--get', 'GO_VERSION'], env=env, text=True, timeout=30).strip()
    if versions['go'] != 'go version go'+expected_go+' linux/amd64':
        raise RuntimeError('actual Go toolchain differs from the source lock')
    if hashlib.sha256(Path('/usr/local/share/pdf-runtime.lock').read_bytes()).digest() != hashlib.sha256(Path('docker/pdf-runtime.lock').read_bytes()).digest():
        raise RuntimeError('installed runtime lock differs from source')
    (reports/'tool-versions.json').write_text(json.dumps(versions, indent=2)+'\n')
    shutil.copyfile('/usr/local/share/ci-packages.tsv', reports/'ci-packages.tsv')
    build_dir = tempfile.mkdtemp(prefix='fixture-build-', dir='/work/tmp')
    fixture_binary = os.path.join(build_dir, 'fixture-bootstrap')
    build_env = {key: value for key, value in env.items() if key not in FIXTURE_KEYS}
    if run(['go', 'build', '-o', fixture_binary, './scripts/ci/fixtures'], reports, 'fixtures-build', 300, build_env):
        return 1
    identity = fixture_binary_identity(fixture_binary)
    (reports/'fixture-binary.json').write_text(json.dumps(identity, indent=2)+'\n')
    if fixture_binary_identity(fixture_binary) != identity:
        raise ValueError('fixture binary changed before execution')
    fixture_exit = run([fixture_binary], reports, 'fixtures', FIXTURE_TIMEOUT, env)
    if fixture_binary_identity(fixture_binary) != identity:
        raise ValueError('fixture binary changed during execution')
    if fixture_exit:
        return 1
    del env['BOOK_READER_ADMIN_DSN']
    env['BOOK_READER_ASSEMBLY_DB'] = '1'
    env['BOOK_ORAL_COMPONENT_PDF'] = '1'
    env['BOOK_HELD_INDICES_PDF'] = '1'
    env['BOOK_SLEEP_PDF'] = '1'
    env['BOOK_PARENT_DOCX_BOUNDARY_PDF'] = '1'
    env['BOOK_OBSERVATION_PDF'] = '1'
    env['BOOK_GROWTH_LOG_LAYOUT'] = '1'
    env['BOOK_DENTAL_PDF'] = '1'
    env['BOOK_FIXED_DAILY_PDF'] = '1'
    env['BOOK_ORAL_COMPONENT_DIR'] = tempfile.mkdtemp(prefix='oral-returned-', dir='/work/tmp')
    env['BOOK_ORAL_RETURNED_COMPONENT'] = '1'
    env['BOOK_GROWTH_LAYOUT_OUTPUT'] = tempfile.mkdtemp(prefix='growth-layout-', dir='/work/tmp')
    env['BOOK_GROWTH_LAYOUT_PDF'] = '1'
    env['BOOK_SOURCE_PICTURE_EVIDENCE'] = tempfile.mkdtemp(prefix='responsive-picture-', dir='/work/tmp')
    env['BOOK_SOURCE_PICTURE_NATIVE'] = '1'
    env['BOOK_COMPACT_LEGACY_OUTPUT'] = tempfile.mkdtemp(prefix='compact-legacy-', dir='/work/tmp')
    env['BOOK_COMPACT_LEGACY_PDF'] = '1'
    env['BOOK_RECORDED_GROWTH_PLAN_PDF'] = '1'
    env['BOOK_RECORDED_GROWTH_PLAN_OUTPUT'] = tempfile.mkdtemp(prefix='recorded-growth-plan-', dir='/work')
    packages = subprocess.check_output(['go', 'list', './...'], env=env, text=True, timeout=120).splitlines()
    (reports/'packages.txt').write_text('\n'.join(packages)+'\n')
    code = run(['go', 'test', '-p=1', '-json', '-count=1', '-timeout=45m', './...'], reports, 'native-full', 3300, env,
               stderr_path=reports/'native-full.stderr.log')
    events, invalid = [], []
    for line in (reports/'native-full.log').read_text().splitlines():
        if not line.strip():
            continue
        try:
            events.append(json.loads(line))
        except json.JSONDecodeError:
            invalid.append('non-JSON command output retained in native-full.log')
    result = validate(events, code, packages)
    result['errors'].extend(invalid)
    (reports/'native-result.json').write_text(json.dumps(result, indent=2)+'\n')
    return int(bool(result['errors']))


if __name__ == '__main__':
    sys.exit(main())
