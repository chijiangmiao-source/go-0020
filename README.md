# Go Task Monitor portable pipeline checkpoint

This orphan-style metadata branch contains only a sanitized pipeline manifest.
It intentionally excludes local paths, runtime logs, model trajectories, credentials, cookies, and temporary artifacts.

Restore on another machine:

```bash
git clone --single-branch --branch pipeline-checkpoint https://github.com/chijiangmiao-source/go-0020.git checkpoint
node checkpoint/restore-portable-checkpoint.mjs ./restored-project
```

To restore directly into Go Task Monitor:

```bash
node scripts/import-pipeline-checkpoint.mjs https://github.com/chijiangmiao-source/go-0020.git
```

Job: pipeline-20260827081428-5d76aa94
Project source: main@73288025ac30668275561104f634a0d948d41d78
Bug baselines: 10
