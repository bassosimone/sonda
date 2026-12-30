# Debian

This file explains how to install sonda on Debian and Ubuntu. See
[debian](../design/debian.md) for how the package works.

## Installing

- There is no APT repository yet: build the package from a source
  checkout (see [building](../developer/building.md)), then install
  it:

  ```sh
  sudo apt install ./sonda_<version>_<arch>.deb
  ```

- The package creates the `_sonda` user and group, and enables and
  starts the daemons (`sonda-etld`, `sonda-measured`, and
  `sonda-scand`).

- Check that the daemons run:

  ```sh
  systemctl status 'sonda-*'
  journalctl -u 'sonda-*'
  ```

- The workflows are disabled by default, so sonda does not measure
  yet. Enable the ones you want (see [workflows](workflows.md)):

  ```sh
  sudo sondactl enable dns.yml
  sudo sondactl enable ndt.yml
  sudo sondactl enable web.yml
  ```

  `sudo` is not needed if you are in the `_sonda` group (see below).

## Joining the `_sonda` Group

- To use `sondactl` and read the results without `sudo`, add your
  user to the `_sonda` group, then log in again:

  ```sh
  sudo usermod -aG _sonda "$USER"
  ```

- The package adds no user to the group: membership is your choice
  (see [systemd](../design/systemd.md)).

## Upgrading

- Build and install the new package as above.

- dpkg keeps your edits to `/etc/sonda`, and asks what to do when
  the new package also changes an edited file.

## Removing

- `sudo apt remove sonda` stops the daemons, and keeps the data and
  the `_sonda` user.

- `sudo apt purge sonda` also removes `/etc/sonda`,
  `/var/spool/sonda`, `/var/lib/sonda`, and the `_sonda` user and
  group.
