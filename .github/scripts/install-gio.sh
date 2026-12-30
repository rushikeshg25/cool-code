#!/usr/bin/env bash
set -euo pipefail
sudo apt-get update
sudo apt-get install -y --no-install-recommends build-essential pkg-config \
  libwayland-dev libx11-dev libx11-xcb-dev libxkbcommon-x11-dev \
  libxcursor-dev libxfixes-dev libvulkan-dev libegl-dev libgles-dev
