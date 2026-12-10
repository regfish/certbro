# Validity Management

German version: [../de/validity-management.md](../de/validity-management.md)

## Overview

`certbro` stores the purchased base lifetime per managed certificate and reuses it for future renewal orders and fresh new orders.

For `example.com`, the stored lifetime can be changed at any time. `certbro` then uses the new value as the purchased base validity for later renewals as long as the value remains within the active schedule-aware limit.

## Change the Stored Lifetime Manually

Example: `example.com` was initially ordered with `3` days and should use `30` days for future renewals.

Update the stored setting:

```sh
sudo certbro update --name example-com --validity-days 30
```

Then run the next renewal as usual:

```sh
sudo certbro renew --name example-com
```

If you want to replace the current certificate immediately with the new purchased base lifetime:

```sh
sudo certbro renew --name example-com --force --validity-days 30
```

For very short-lived certificates, keep the lead times below the purchased base lifetime. Example for a `3` day certificate:

```sh
sudo certbro issue \
  --name example-com \
  --common-name example.com \
  --validity-days 3 \
  --renew-before-days 2 \
  --reissue-lead-days 2
```

## Automatic Lifetime Adjustment

`certbro` follows the CA/B Forum validity schedule, but with a one-day safety margin. That means `certbro` starts using the upcoming lower limit one day before the official transition date.

Official CA/B Forum maximum lifetimes:

- from `2026-03-15`: `200` days
- from `2027-03-15`: `100` days
- from `2029-03-15`: `47` days

The 100-day step does not reach `certbro` on the CA/B Forum date. DigiCert issues at most `99` days from `2027-03-01`, and the regfish API rejects day-priced terms above `99` days from `2027-02-15`, so that an order still waiting for validation cannot issue shorter than it was billed. `certbro` therefore switches on `2027-02-15`.

`certbro` limits and schedule-aware defaults:

- from `2026-03-14`: maximum `200` days, default `199`
- from `2027-02-15`: maximum `99` days, default `98`
- from `2029-03-14`: maximum `47` days, default `46`

The default stays one day below the maximum, as for the other steps.

## What Happens to Older Stored Values

If a managed certificate still stores a now-too-large value, `certbro renew` adjusts it automatically before ordering.

Example:

- `example.com` was previously stored with `199` days
- the renewal happens on or after `2027-02-15`
- the next effective order uses `98` days
- the stored `validity_days` is updated during renewal processing as the managed state is refreshed

This auto-adjustment applies to stored values during renewal processing. Explicit CLI input remains strict:

- `certbro issue --validity-days ...` is validated immediately
- `certbro update --validity-days ...` is validated immediately
- `certbro renew --validity-days ...` is validated immediately
- the same timing rules also apply to `certbro issue-pair` and `certbro import`

So `certbro` keeps existing managed certificates operational across future schedule changes, while still rejecting explicitly invalid new inputs.
