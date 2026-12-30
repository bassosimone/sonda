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

- To disable a workflow, and to enable it again:

  ```sh
  sondactl disable ndt.yml
  sondactl enable ndt.yml
  ```

- `sondactl` needs `sudo` unless you are in the `_sonda` group (see
  [debian](debian.md#joining-the-_sonda-group)).

- `sondactl disable` creates a marker with the same name in
  `/var/lib/sonda/scan/disabled`, so it also disables your copy in
  `/etc/sonda/workflows`, if any.

## Running a Workflow Now

- To run a workflow at once, also when it is disabled:

  ```sh
  sondactl trigger ndt.yml
  ```

- If another workflow is running, the workflow runs after it.

- To cancel the run, pending or running, use its job ID, which
  `sondactl trigger` prints. To list the job IDs:

  ```sh
  sondactl jobs
  sondactl cancel JOBID
  ```

- To run a workflow and print its events until the end:

  ```sh
  sondactl journal -f -j "$(sondactl trigger ndt.yml)"
  ```

- To print the recent events of the workflow, and then the new ones
  (Ctrl-C to stop):

  ```sh
  sondactl journal -f -w ndt.yml
  ```

  It prints one JSON object per line. Add `-o short` to print one
  line per event that it can format, dropping the other events.

## When Changes Take Effect

- Scan reads the workflow files and the markers each time it wakes up
  to run a workflow, so a change takes effect at the next run (e.g.,
  within about 12 minutes, since the default `dns` workflow is
  `@frequent`).

- The `sondactl` commands take effect at once.

- To apply a change to the files at once, restart scan:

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

- Changing a workflow file requires `sudo`, also for the members of
  the `_sonda` group.
