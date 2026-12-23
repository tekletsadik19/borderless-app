#!/usr/bin/env bash
# On-demand control of the Borderless AWS server from your Mac.
#   server.sh setup   one time: creates the VM, firewall, key and Elastic IP (costs credits while it exists)
#   server.sh up      start the VM, wait until the API answers, print the URL
#   server.sh down    stop the VM (compute stops billing; the disk and its data stay)
#   server.sh status  running or stopped, plus the URL
#   server.sh deploy  copy backend/ to the VM and (re)start the CORE stack (fits 4 GB)
#   server.sh svc start|stop <name>...  run an optional service only when needed
#   server.sh svc ls  running containers and memory
#   server.sh ssh     open a shell on the VM
#   server.sh destroy delete everything (data is lost; billing goes to $0)
#   server.sh fresh   setup + deploy in one go (about 15 min); the URL changes every time
set -euo pipefail
cd "$(dirname "$0")/../.."  # backend/
REGION="${AWS_REGION:-eu-central-1}"
TYPE="${INSTANCE_TYPE:-c7i-flex.large}"   # Free-plan eligible, 4 GB RAM; check the console price first
NAME=borderless-server
STATE=deploy/aws/.state                     # ids of what setup created (git-ignored)
KEY=deploy/aws/.borderless-server.pem
aws() { command aws --region "$REGION" "$@"; }
load() { [[ -f $STATE ]] || { echo "Run: $0 setup" >&2; exit 1; }; source "$STATE"; }
# Always on. Includes what these need (compliance -> audit, notifications; transfers -> temporal).
CORE="postgres identity-auth audit notifications partner-adapters compliance recipients ledger wallet quotes-fx temporal transfers public-edge"
# Optional, start on demand: savings scheduler billpay growth chat realtime-gateway back-office reconciliation
dc() { echo "cd borderless/backend && PUBLIC_HOST=$(host) COMPOSE_PARALLEL_LIMIT=2 docker compose --profile savings -f docker-compose.yml -f deploy/aws/docker-compose.aws.yml"; }
host() { echo "${IP//./-}.sslip.io"; }

case "${1:-}" in
setup)
  [[ -f $STATE ]] && { echo "Already set up ($STATE)."; exit 0; }
  VPC=$(aws ec2 describe-vpcs --filters Name=isDefault,Values=true --query 'Vpcs[0].VpcId' --output text)
  SG=$(aws ec2 create-security-group --group-name "$NAME" --description "$NAME" --vpc-id "$VPC" --query GroupId --output text)
  for p in 22 80 443; do aws ec2 authorize-security-group-ingress --group-id "$SG" --protocol tcp --port "$p" --cidr 0.0.0.0/0 >/dev/null; done
  aws ec2 create-key-pair --key-name "$NAME" --query KeyMaterial --output text > "$KEY"; chmod 600 "$KEY"
  AMI=$(aws ssm get-parameter --name /aws/service/canonical/ubuntu/server/24.04/stable/current/amd64/hvm/ebs-gp3/ami-id --query Parameter.Value --output text)
  ID=$(aws ec2 run-instances --image-id "$AMI" --instance-type "$TYPE" --key-name "$NAME" --security-group-ids "$SG" \
    --block-device-mappings 'DeviceName=/dev/sda1,Ebs={VolumeSize=30,VolumeType=gp3}' \
    --tag-specifications "ResourceType=instance,Tags=[{Key=Name,Value=$NAME}]" \
    --user-data '#!/bin/bash
curl -fsSL https://get.docker.com | sh
usermod -aG docker ubuntu' --query 'Instances[0].InstanceId' --output text)
  ALLOC=$(aws ec2 allocate-address --domain vpc --query AllocationId --output text)
  aws ec2 wait instance-running --instance-ids "$ID"
  aws ec2 associate-address --instance-id "$ID" --allocation-id "$ALLOC" >/dev/null
  IP=$(aws ec2 describe-addresses --allocation-ids "$ALLOC" --query 'Addresses[0].PublicIp' --output text)
  printf 'ID=%s\nSG=%s\nALLOC=%s\nIP=%s\n' "$ID" "$SG" "$ALLOC" "$IP" > "$STATE"
  echo "Created. Backend URL: https://$(host)  (next: $0 deploy)" ;;
up)
  load; aws ec2 start-instances --instance-ids "$ID" >/dev/null; aws ec2 wait instance-running --instance-ids "$ID"
  echo -n "Waiting for the API"; until curl -fsS -m 5 -o /dev/null "https://$(host)/healthz-probe" 2>/dev/null || [[ $(curl -s -m 5 -o /dev/null -w '%{http_code}' "https://$(host)/") == 404 ]]; do echo -n .; sleep 5; done
  echo; echo "Up: https://$(host)" ;;
down)
  load; aws ec2 stop-instances --instance-ids "$ID" >/dev/null; aws ec2 wait instance-stopped --instance-ids "$ID"; echo "Stopped (compute billing off; disk and Elastic IP still bill a little)." ;;
status)
  load; S=$(aws ec2 describe-instances --instance-ids "$ID" --query 'Reservations[0].Instances[0].State.Name' --output text); echo "$S  https://$(host)" ;;
deploy)
  load; SSH="ssh -i $KEY -o StrictHostKeyChecking=accept-new ubuntu@$IP"
  until $SSH true 2>/dev/null; do sleep 5; done
  until $SSH 'docker ps' >/dev/null 2>&1; do sleep 5; done
  # The images build from the repo root (compose context is ".."), so send the root without the mobile apps.
  rsync -az --delete -e "ssh -i $KEY" --exclude .git --exclude android --exclude ios --exclude web --exclude design --exclude assets \
    --exclude docs --exclude 'deploy/aws/.state' --exclude '*.pem' --exclude .build --exclude build ../ "ubuntu@$IP:borderless/"
  # 4 GB RAM is too little for parallel Go builds: add swap once and build two images at a time.
  $SSH 'swapon --show | grep -q . || { sudo fallocate -l 4G /swapfile && sudo chmod 600 /swapfile && sudo mkswap /swapfile >/dev/null && sudo swapon /swapfile; }'
  $SSH "cd borderless/backend && COMPOSE_PARALLEL_LIMIT=2 PUBLIC_HOST=$(host) docker compose --profile savings -f docker-compose.yml -f deploy/aws/docker-compose.aws.yml up -d --build $CORE"
  echo "Deployed: https://$(host)" ;;
svc)
  load; SSH="ssh -i $KEY ubuntu@$IP"; shift; ACT="${1:-ls}"; shift || true
  case "$ACT" in
    start) $SSH "$(dc) up -d $*" ;;
    stop)  $SSH "$(dc) stop $*" ;;
    ls)    $SSH 'docker stats --no-stream --format "{{.Name}}\t{{.MemUsage}}" | sort; free -m | sed -n 2,3p' ;;
    *) echo "svc start|stop|ls [names]" >&2; exit 1 ;;
  esac ;;
fresh) "$0" setup && "$0" deploy ;;
ssh) load; exec ssh -i "$KEY" "ubuntu@$IP" ;;
destroy)
  load; read -rp "Delete the VM, its data and the IP? [type yes] " a; [[ $a == yes ]] || exit 1
  aws ec2 terminate-instances --instance-ids "$ID" >/dev/null; aws ec2 wait instance-terminated --instance-ids "$ID"
  aws ec2 release-address --allocation-id "$ALLOC"; aws ec2 delete-security-group --group-id "$SG"; aws ec2 delete-key-pair --key-name "$NAME"
  rm -f "$STATE" "$KEY"; echo "Destroyed." ;;
*) sed -n 2,14p "$0"; exit 1 ;;
esac
