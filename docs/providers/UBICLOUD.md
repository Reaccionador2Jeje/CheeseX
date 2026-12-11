# Ubicloud provider adapter

CheeseX includes an initial Go client for the Ubicloud REST API.

## What this adapter does

- Authenticates with a Ubicloud personal access token using HTTP Bearer authentication.
- Lists and inspects VMs.
- Implements start and stop operations.
- Contains a VM creation method that is **disabled by default**.
- Includes HTTP-mocked tests; tests do not contact Ubicloud and cannot create billable resources.

API base URL: `https://api.ubicloud.com`.

## Configuration

Set these values in the environment where the CheeseX control-plane integration runs:

```sh
UBICLOUD_API_URL=https://api.ubicloud.com
UBICLOUD_PROJECT_ID=your-project-id
UBICLOUD_LOCATION=eu-central-h1
UBICLOUD_API_TOKEN=your-personal-access-token
```

Never commit the token or paste it into an issue/chat. The adapter does not read secrets from source files.

In Go, initialize the client with `ubicloud.FromEnv()`. VM creation remains disabled because `FromEnv` never enables provisioning. Enabling `Config.AllowProvisioning` requires an explicit code-level decision after the account owner reviews pricing and billing.

## Cost and availability warning

Ubicloud's managed compute is a paid service. Its published Compute page lists burstable-1 at approximately US$10.47/month in the referenced locations, billed by the minute, and says rates/regions may vary. The open-source AGPL-3.0 repository can be self-hosted, but self-hosting still requires physical infrastructure and operations.

CheeseX must not automatically create VMs, enable a paid plan, accept terms, or attach a payment method. The first integration phase is code and mocked tests only.

## Current API surface

The client follows Ubicloud's published OpenAPI contract:

- `GET /project/{project_id}/location/{location}/vm`
- `GET /project/{project_id}/location/{location}/vm/{vm_reference}`
- `POST /project/{project_id}/location/{location}/vm/{vm_reference}/start`
- `POST /project/{project_id}/location/{location}/vm/{vm_reference}/stop`
- `POST /project/{project_id}/location/{location}/vm/{vm_reference}` (guarded VM creation)
- `DELETE /project/{project_id}/location/{location}/vm/{vm_reference}` (available in the low-level client; not wired to CXVI UI/API)

References:
- https://github.com/ubicloud/ubicloud
- https://raw.githubusercontent.com/ubicloud/ubicloud/main/openapi/openapi.yml
- https://www.ubicloud.com/use-cases/ubicloud-compute
