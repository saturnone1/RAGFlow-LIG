"""Export a verified server-only update without rebuilding personal OCR clients."""

import argparse
import json
import shutil
import tempfile
from pathlib import Path

import yaml

import build_release as release
import server_manifests


def package(image, work, output, logs):
    output, work = output.resolve(), work.resolve()
    if output.exists() or output == release.ROOT or release.ROOT in output.parents:
        raise ValueError('Use a new output directory outside the source checkout')
    before = release.source_inventory()
    metadata = json.loads(release.run('docker', 'image', 'inspect', image, capture=True))[0]
    if metadata['Os'] != 'linux' or metadata['Architecture'] != 'amd64':
        raise ValueError('Expected linux/amd64 server image')
    # The current UI/catalog files are unchanged; verify against the reviewed base
    # while binding the changed Go binary to the new work-tree build.
    reviewed = json.loads((release.SOURCE / 'artifacts.json').read_text(encoding='utf-8'))
    expected = dict(reviewed['serverFilesSha256'])
    binary_hash = release.sha256(work / 'bin/ragflow_server')
    expected['/ragflow/bin/ragflow_server'] = binary_hash
    release.RELEASE['server']['ragflow'] = image
    release.verify_server_sources({'serverFilesSha256': expected, 'binarySha256': binary_hash})
    output.mkdir(parents=True)
    with tempfile.TemporaryDirectory(prefix='lig-server-yaml-') as temporary:
        temporary = Path(temporary)
        server_manifests.render(release.RELEASE['server'], temporary)
        job = next(yaml.safe_load_all((temporary / 'migrate.yaml').read_text(encoding='utf-8')))
        job['metadata']['name'] = 'lig-ragflow-api-key-text-20261126-1'
        (output / 'migration.yaml').write_text(yaml.safe_dump(job, allow_unicode=True, sort_keys=False), encoding='utf-8')
    patch = {'spec': {'template': {'spec': {'containers': [
        {'name': 'service', 'image': image, 'imagePullPolicy': 'Never'}]}}}}
    (output / 'server-image.patch.yaml').write_text(yaml.safe_dump(patch, sort_keys=False), encoding='utf-8')
    shutil.copyfile(release.SOURCE / 'SERVER-KEY-UPDATE.ko.txt', output / 'README.ko.txt')
    evidence = output / 'verification'
    evidence.mkdir()
    for log in logs:
        if not log.is_file() or not log.stat().st_size:
            raise ValueError('Missing verification log: ' + str(log))
        shutil.copyfile(log, evidence / log.name)
    release.export_images(output / 'images.tar.gz', [image], {image: metadata['Id']})
    if release.source_inventory() != before:
        raise ValueError('Sources changed while packaging')
    if json.loads(release.run('docker', 'image', 'inspect', image, capture=True))[0]['Id'] != metadata['Id']:
        raise ValueError('Image changed while packaging')
    result = {'version': image.split(':', 1)[1], 'scope': 'server-only',
              'imageIds': {image: metadata['Id']}, 'binarySha256': binary_hash,
              'baseRelease': reviewed['version'], 'clientImagesChanged': False,
              'imageArchivesVerified': True, 'hostControlScriptsIncluded': False,
              'companyRuntimeValidated': False, 'realModelInference': False,
              'sourceSha256': before, 'files': {}}
    for path in sorted(output.rglob('*')):
        if path.is_file():
            result['files'][path.relative_to(output).as_posix()] = {
                'bytes': path.stat().st_size, 'sha256': release.sha256(path)}
    (output / 'manifest.json').write_text(json.dumps(result, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    print('COMPLETE: ' + str(output), flush=True)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--image', required=True)
    parser.add_argument('--work', required=True, type=Path)
    parser.add_argument('--output', required=True, type=Path)
    parser.add_argument('--log', action='append', required=True, type=Path)
    args = parser.parse_args()
    package(args.image, args.work, args.output, args.log)
