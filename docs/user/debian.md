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
  sudo sondactl enable dns
  sudo sondactl enable ndt
  sudo sondactl enable web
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

## Using the GUI

- On a desktop, you can control the workflows and follow the logs using
  a window. Install the packages that it needs, which sonda only
  suggests, and start it as a member of the `_sonda` group:

  ```sh
  sudo apt install gir1.2-webkit-6.0 gjs
  sondactl gui
  ```

## Upgrading

- Build and install the new package as above.

- dpkg keeps your edits to `/etc/sonda`, and asks what to do when
  the new package also changes an edited file.

- When upgrading from v0.16.0 or older, enable the workflows again (see
  "Installing" above). Otherwise, sonda does not measure.

## Removing

- `sudo apt remove sonda` stops the daemons, and keeps the data and
  the `_sonda` user.

- `sudo apt purge sonda` also removes `/etc/sonda`,
  `/var/spool/sonda`, `/var/lib/sonda`, and the `_sonda` user and
  group.
