---
title: Package Smoke Test
lang: en
use: letterhead
css: tables.css
letterhead:
  company: Example Corp
  city: Springfield
---

<p class="sender">{= require("letterhead").sender() =}</p>

# Offer

The page size, the colors and the sender line come from the
letterhead package in $GLUPATH, the table rules from tables.css,
found there as well.

| Item    | Price |
| ------- | ----: |
| Design  |   400 |
| Layout  |   250 |
