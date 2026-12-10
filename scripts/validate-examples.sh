#!/usr/bin/env bash
# Runs terraform validate on every example against a local build of the provider.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

go build -C "$root" -o "$work/bin/terraform-provider-ripe" .

# dev_overrides makes Terraform use the local build without a registry download
cat > "$work/tf.rc" <<EOF
provider_installation {
  dev_overrides {
    "registry.terraform.io/willhaben/ripe" = "$work/bin"
  }
  direct {}
}
EOF

terraform fmt -check -recursive "$root/examples"

failed=0
for dir in "$root"/examples/provider "$root"/examples/resources/* "$root"/examples/data-sources/*; do
  [ -d "$dir" ] || continue
  case_dir="$work/cases/${dir#"$root"/examples/}"
  mkdir -p "$case_dir"
  cp "$dir"/*.tf "$case_dir"/
  cat > "$case_dir/versions_test.tf" <<'EOF'
terraform {
  required_providers {
    ripe = { source = "willhaben/ripe" }
  }
}
EOF
  if ! out=$(cd "$case_dir" && TF_CLI_CONFIG_FILE="$work/tf.rc" terraform validate -no-color 2>&1); then
    echo "FAIL ${dir#"$root"/}"
    echo "$out" | sed -n '/Error:/,$p'
    failed=1
  else
    echo "ok   ${dir#"$root"/}"
  fi
done
exit "$failed"
