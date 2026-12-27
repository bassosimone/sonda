# Workflows

This file explains how to change what sonda measures on Debian and
Ubuntu. See `sonda-workflow(5)` for the file format, and
[scand](../design/scand.md) for how scan runs the workflows.

## Where the Workflows Are

- `/etc/sonda/scan` holds the default workflows (`daily.yml`,
  `frequent.yml`, and `hourly.yml`). Do not edit them: the package
  owns them, and they may change at the next upgrade.

- `/var/lib/sonda/scan` holds your workflows. A file there with the
  same name as a default replaces it.

## Changing a Workflow

- Copy the default, so that `_sonda` owns the copy:

  ```sh
  sudo install -o _sonda -g _sonda -m 0640 \
      /etc/sonda/scan/frequent.yml /var/lib/sonda/scan/frequent.yml
  ```

- Edit the copy. `sudoedit` keeps the owner of the file:

  ```sh
  sudoedit /var/lib/sonda/scan/frequent.yml
  ```

- To add a workflow, create a file with a new name in the same way.

- For example, to archive the results, enable the `archive` trigger
  in your copy. The default workflows only update the metrics.

## When Changes Take Effect

- Scan reads the workflow files each time it wakes up to run a
  workflow, so a change takes effect at the next run (e.g., within
  about 12 minutes with the default `@frequent` workflow).

- To apply a change at once, restart scan:

  ```sh
  sudo systemctl restart sonda-scand
  ```

- Check the logs: scan logs a warning (`loading workflow spec`) for
  each file that fails to load, and does not run it. When the file
  replaces a default, the default does not run either.

  ```sh
  journalctl -u sonda-scand
  ```

## Known Limitations

- Editing requires `sudo`, also for the members of the `_sonda`
  group.

- There is no clean way to disable a default workflow. A file in
  `/var/lib/sonda/scan` with the same name and an empty list of steps
  disables it, because the file fails to load, but scan logs a
  warning at every run.
