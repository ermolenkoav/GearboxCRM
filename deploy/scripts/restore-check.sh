#!/bin/sh
# Verifies the latest backup restores: runs on the instance via SSM, restores into a
# temporary database and counts orders.  make restore-check
set -eu
cd "$(dirname "$0")/../.."
INSTANCE=$(terraform -chdir=deploy/terraform output -raw instance_id)
REGION=${AWS_REGION:-eu-central-1}
SCRIPT='set -e; . /etc/gearboxcrm/env; k=$(aws s3 ls s3://$GB_BUCKET/backups/daily/ | sort | tail -1 | awk "{print \$4}"); aws s3 cp --only-show-errors s3://$GB_BUCKET/backups/daily/$k /tmp/check.dump; su postgres -c "dropdb --if-exists restore_check; createdb restore_check; pg_restore -d restore_check --no-owner /tmp/check.dump; psql -At -d restore_check -c \"select '"'"'orders: '"'"' || count(*) from orders\"; dropdb restore_check"; rm -f /tmp/check.dump; echo "backup $k OK"'
CMD=$(aws ssm send-command --region "$REGION" --instance-ids "$INSTANCE" --document-name AWS-RunShellScript \
  --parameters "$(printf '{"commands":[%s]}' "$(printf '%s' "$SCRIPT" | python3 -c 'import json,sys;print(json.dumps(sys.stdin.read()))')")" \
  --query Command.CommandId --output text)
aws ssm wait command-executed --region "$REGION" --command-id "$CMD" --instance-id "$INSTANCE"
aws ssm get-command-invocation --region "$REGION" --command-id "$CMD" --instance-id "$INSTANCE" --query StandardOutputContent --output text
