#!/bin/sh
# Release: build linux/arm64, upload to S3, install via SSM (no SSH). Requires the AWS CLI
# with credentials and terraform outputs (run from the repo root):  make deploy
set -eu
cd "$(dirname "$0")/../.."
VERSION=${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || date +%Y%m%d%H%M)}
BUCKET=$(terraform -chdir=deploy/terraform output -raw bucket)
INSTANCE=$(terraform -chdir=deploy/terraform output -raw instance_id)
REGION=${AWS_REGION:-eu-central-1}

CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o bin/gearboxcrm-linux-arm64 ./cmd/gearboxcrm
aws s3 cp --only-show-errors bin/gearboxcrm-linux-arm64 "s3://$BUCKET/releases/$VERSION/gearboxcrm"
CMD=$(aws ssm send-command --region "$REGION" --instance-ids "$INSTANCE" --document-name AWS-RunShellScript \
  --parameters "commands=[\"/usr/local/bin/gearboxcrm-update $VERSION\"]" --query Command.CommandId --output text)
aws ssm wait command-executed --region "$REGION" --command-id "$CMD" --instance-id "$INSTANCE"
aws ssm get-command-invocation --region "$REGION" --command-id "$CMD" --instance-id "$INSTANCE" --query StandardOutputContent --output text
echo "deployed $VERSION"
