# Prometheus

This file explains how to collect the sonda metrics with Prometheus,
and show them with Grafana, on Debian and Ubuntu. See
[etld](../design/etld.md) for what the metrics mean.

## Exporting the Metrics

- Scan can serve the metrics over HTTP, at `/metrics`. This is off by
  default. To enable it, edit `/etc/sonda/config.toml`:

  ```toml
  [metrics.http]
  address = "127.0.0.1:9774"
  ```

- Then restart scan:

  ```sh
  sudo systemctl restart sonda-scand
  ```

- Check that it works:

  ```sh
  curl http://127.0.0.1:9774/metrics
  ```

- The metrics about the resource usage of the daemons appear at
  once. The measurement metrics appear after the first workflows run,
  e.g.,
  `sonda_ptnop_spans_total` and `sonda_ndt_last_speed_bits_per_second`.

## Scraping with Prometheus

- Install Prometheus:

  ```sh
  sudo apt install prometheus
  ```

- By default, Prometheus listens on all the addresses (port 9090).
  To restrict it to localhost, set its arguments in
  `/etc/default/prometheus`:

  ```sh
  ARGS="--web.listen-address=127.0.0.1:9090"
  ```

  Then restart it (`sudo systemctl restart prometheus`).

- `apt` may also install `prometheus-node-exporter`, which listens on
  all the addresses too (port 9100). To restrict it, set its
  arguments in `/etc/default/prometheus-node-exporter`:

  ```sh
  ARGS="--web.listen-address=127.0.0.1:9100"
  ```

  Then restart it (`sudo systemctl restart prometheus-node-exporter`).

- Add a `sonda` job to the `scrape_configs` list in
  `/etc/prometheus/prometheus.yml`:

  ```yaml
    - job_name: sonda
      static_configs:
        - targets: ["127.0.0.1:9774"]
  ```

- Then restart Prometheus:

  ```sh
  sudo systemctl restart prometheus
  ```

- In the Prometheus web UI (`http://127.0.0.1:9090` by default), the
  `sonda` target should be up.

## Known Limitations

- Only loopback addresses work: the unit restricts scan to localhost
  (see [systemd](../design/systemd.md)), and scan accepts only
  requests whose `Host` is `localhost`, `127.0.0.1`, or `::1`. So
  Prometheus must run on the same host.

## Grafana

Grafana makes the metrics easier to read, and sonda ships a dashboard
(`/usr/share/sonda/grafana/sonda.json`).

- [Install Grafana from the Grafana APT repository](https://grafana.com/docs/grafana/latest/setup-grafana/installation/debian/):

- By default, Grafana listens on all the addresses (port 3000). To
  restrict it to localhost, set `http_addr` in the `[server]` section
  of `/etc/grafana/grafana.ini` (see [Configure
  Grafana](https://grafana.com/docs/grafana/latest/setup-grafana/configure-grafana/)):

  ```ini
  [server]
  http_addr = 127.0.0.1
  ```

- Then enable and start it:

  ```sh
  sudo systemctl enable --now grafana-server
  ```

- Open `http://127.0.0.1:3000`, log in, and add a Prometheus data
  source with the URL `http://127.0.0.1:9090`.

- Import `/usr/share/sonda/grafana/sonda.json` (Dashboards, New, Import), and
  select the Prometheus data source in the `Data source` variable.

- The ndt panels stay empty until the `ndt` workflow runs an ndt
  test: `sondactl debug ndt` does not update the metrics.
