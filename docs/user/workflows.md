# Workflows

This file explains how to change what sonda measures on Debian and
Ubuntu. See `sonda-workflow(5)` for the file format, and
[scand](../design/scand.md) for how scan runs the workflows.

## Where the Workflows Are

- `/usr/share/sonda/workflows` holds the default workflows (`dns.yml`,
  `ndt.yml`, and `web.yml`). Do not edit them: the package owns them,
  and an upgrade replaces them.

- The name of a workflow is its file name without `.yml` (e.g., `dns`).

- `/etc/sonda/workflows` holds your workflows. A file there with the
  same name as a default replaces it. The package never changes this
  directory.

- `/var/lib/sonda/scan/state` holds the state of each workflow, such
  as whether it is enabled. Do not edit it: use `sondactl`.

## Changing a Workflow

- Copy the default, then edit the copy:

  ```sh
  sudo cp /usr/share/sonda/workflows/dns.yml /etc/sonda/workflows/
  sudoedit /etc/sonda/workflows/dns.yml
  ```

- To add a workflow, create a file with a new name in
  `/etc/sonda/workflows`, then enable it.

- For example, to archive the results, enable the `archive` trigger
  in your copy. The default workflows only update the metrics.

## Enabling a Workflow

- To list the workflows, whether they are enabled, and when they run
  next:

  ```sh
  sondactl workflows
  ```

- The workflows are disabled by default. To run a workflow on schedule,
  and to stop doing that:

  ```sh
  sondactl enable ndt
  sondactl disable ndt
  ```

- `sondactl` needs `sudo` unless you are in the `_sonda` group (see
  [debian](debian.md#joining-the-_sonda-group)).

- A default workflow and your copy in `/etc/sonda/workflows` have the
  same name, so they share the same state.

## Running a Workflow Now

- To run a workflow at once, also when it is disabled:

  ```sh
  sondactl trigger ndt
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
  sondactl journal -f -j "$(sondactl trigger ndt)"
  ```

- To print the recent events of the workflow, and then the new ones
  (Ctrl-C to stop):

  ```sh
  sondactl journal -f -w ndt
  ```

  It prints one JSON object per line. Add `-o short` to print one
  line per event that it can format, dropping the other events.

## When Changes Take Effect

- Scan reads the workflow files each time it wakes up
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
