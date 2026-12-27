# Workflows

This file explains how to change what sonda measures on Debian and
Ubuntu. See `sonda-workflow(5)` for the file format, and
[scand](../design/scand.md) for how scan runs the workflows.

## Where the Workflows Are

- `/usr/share/sonda/workflows` holds the default workflows (`dns.yml`,
  `ndt.yml`, and `web.yml`). Do not edit them: the package owns them,
  and an upgrade replaces them.

- `/etc/sonda/workflows` holds your workflows. A file there with the
  same name as a default replaces it. The package never changes this
  directory.

- `/var/lib/sonda/scan/disabled` holds the disabled markers (see
  Disabling a Workflow).

## Changing a Workflow

- Copy the default, then edit the copy:

  ```sh
  sudo cp /usr/share/sonda/workflows/dns.yml /etc/sonda/workflows/
  sudoedit /etc/sonda/workflows/dns.yml
  ```

- To add a workflow, create a file with a new name in
  `/etc/sonda/workflows`.

- For example, to archive the results, enable the `archive` trigger
  in your copy. The default workflows only update the metrics.

## Disabling a Workflow

- To disable a workflow, create a file with the same name:

  ```sh
  sudo touch /var/lib/sonda/scan/disabled/ndt.yml
  ```

- To enable it again, remove the file:

  ```sh
  sudo rm /var/lib/sonda/scan/disabled/ndt.yml
  ```

- The marker applies to the file name, so it also disables your copy
  in `/etc/sonda/workflows`, if any.

## When Changes Take Effect

- Scan reads the workflow files and the markers each time it wakes up
  to run a workflow, so a change takes effect at the next run (e.g.,
  within about 12 minutes, since the default `dns` workflow is
  `@frequent`).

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

- Changing or disabling a workflow requires `sudo`, also for the
  members of the `_sonda` group.
