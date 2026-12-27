# Explorer

This file explains how to browse the archived results with the
metrics explorer, a [Streamlit](https://streamlit.io/) app in
`research/explorer.py`.

## Preparing the Data

- The explorer reads the ptnop archive at
  `/var/lib/sonda/archive/ptnop`. The default workflows do not
  archive: enable the `archive` trigger in a copy of `dns.yml` or
  `web.yml` (see [workflows](workflows.md)).

- The archive is readable by the `_sonda` group only (see
  [debian](debian.md#joining-the-_sonda-group)).

## Running

- The explorer runs from a source checkout and needs
  [uv](https://docs.astral.sh/uv/):

  ```sh
  uv run streamlit run research/explorer.py [-- [--archive-dir DIR] [--qoe-dir DIR]]
  ```

- It also reads the historical qoe Parquet files (default:
  `/var/lib/sonda/metrics/qoe`). When both sources contain a span, it
  uses the archive. Pass an empty string to skip a source.
