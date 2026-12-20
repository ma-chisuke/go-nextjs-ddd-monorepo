# identity

The provider of OpenID Connect of one environment (TPL-0030): a user pool of Amazon Cognito with managed login, at a prefix domain of Amazon Cognito, and the client of the web server in it.

| Resource | What it is |
|---|---|
| The user pool `<environment>-identity` | The people who sign in, on the plan Essentials, which managed login needs. It refuses to be deleted when `deletion_protection` is true |
| The domain `<domain_prefix>.auth.<Region>.amazoncognito.com` | Where managed login shows its screens: sign-in, sign-up, the confirmation of an address, and a forgotten password |
| The client `web` | The client of the web server: public, without a secret, with the authorization code flow |
| The style of the client | The style of Amazon Cognito. Managed login shows no screen to a client without one, and Amazon Cognito gives none to a client that the API creates |
| A group for each entry of `groups` | The roles, such as `staff` |

## What a person does

- A person signs up on the screens of managed login with an email address and a password, and confirms the address with a code that Amazon Cognito sends there. The address is the name with which the person signs in, in any case.
- A person who forgot the password gets a code at the confirmed address.
- A person in no group has no role. An operator adds a person to a group by hand ([Deploy to AWS](../../../docs/guides/deploy.md#after-the-first-apply)); the module creates no person.
- Amazon Cognito lists the groups of a person in the claim `cognito:groups` of the ID token, and leaves the claim out for a person in no group, whom the web server reads as a person without a role. A group that a person joins counts from the next sign-in.

## What the web tasks get

The output `environment_variables` holds the variables of the web tasks that name the provider, and the unit of web passes them on to the module [web](../web/README.md).

| Variable | Value |
|---|---|
| `OIDC_ISSUER_URL` | The issuer of the user pool, `https://cognito-idp.<Region>.amazonaws.com/<ID of the user pool>`, under which its discovery document lies |
| `OIDC_CLIENT_ID` | The ID of the client `web` |
| `OIDC_ROLES_CLAIM` | `cognito:groups` |
| `OIDC_SIGN_OUT_URL` | `https://<domain>/logout?client_id=<ID of the client>&logout_uri=<the origin, encoded>`. The logout endpoint of Amazon Cognito takes `logout_uri` where OpenID Connect has `post_logout_redirect_uri`, so the module builds the whole address, and the web server sends a person there as it is |
| `WEB_ORIGIN` | `web_origin` |

There is no `OIDC_CLIENT_SECRET`: the client is public, and PKCE proves that a code is its own.

## The addresses that the client allows

The client allows one callback, `web_origin` followed by `callback_path`, and one address after the sign-out, `web_origin` itself.
Amazon Cognito refuses a sign-in whose `redirect_uri` differs from an allowed callback in one character, so the web server must build the same address.
It builds it from `WEB_ORIGIN`, which the module hands it from the same input, and from `callbackPath` of `frontend/src/lib/session/cookies.ts`, which the unit reads for `callback_path`.
The module web refuses a `WEB_ORIGIN` other than `https://<domain_name>`, the origin at which its load balancer serves the site, and the unit builds `web_origin` from the same domain name.

## The way to the provider

The web tasks reach the domain of the user pool and the endpoints under the issuer over the internet alone.
"VPC endpoints don't accept requests for user pool domains", and Amazon Cognito publishes no list of the addresses of its domains ([Amazon Cognito and AWS PrivateLink](https://docs.aws.amazon.com/cognito/latest/developerguide/vpc-interface-endpoints.html)).
So the private subnets have a NAT gateway (the module [network](../network/README.md)), and the group of the web tasks allows HTTPS to any address (the module [web](../web/README.md#the-one-way-out)).
The groups of the contexts allow no address outside the VPC.

## Mail

Amazon Cognito sends the mail of the user pool itself, from `no-reply@verificationemail.com`, within a limit of mail a day for the account.
That serves stg and a first trial, not a product: [Deploy to AWS](../../../docs/guides/deploy.md#the-mail-of-the-user-pool) names the limit, and what a product changes to send through Amazon SES.

## A domain of your own

The module puts managed login at a prefix domain of Amazon Cognito, which needs nothing of the team.
A project that wants its own, such as `id.example.com`, changes the module:

1. Request a certificate for the domain in AWS Certificate Manager in US East (N. Virginia), whatever the Region of the user pool: the domain is served through a distribution of Amazon CloudFront. The module then needs a provider for `us-east-1`.
2. Give `aws_cognito_user_pool_domain` the whole domain name in `domain`, and the certificate in `certificate_arn`.
3. Make sure that the parent domain, such as `example.com`, has an A record: Amazon Cognito refuses a custom domain whose parent does not resolve.
4. Point the domain at the distribution, `cloudfront_distribution` of the domain, with an alias record in the hosted zone.
5. Build `OIDC_SIGN_OUT_URL` from the new domain. The issuer, and so `OIDC_ISSUER_URL`, stays under `cognito-idp`.

[Using your own domain for managed login](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-add-custom-domain.html) describes each step.

## Not yet applied to AWS

`make rehearse-infra` applies the module to AWS Emulator, with the values of stg, and plans it with the values of prd.
The emulator does not serve the endpoints of a user pool domain, so no check has signed a person in at the user pool: [Deploy to AWS](../../../docs/guides/deploy.md#what-the-first-apply-must-confirm) lists what the first apply must confirm.

<!-- BEGIN_TF_DOCS -->
## Requirements

| Name | Version |
| ---- | ------- |
| terraform | >= 1.17 |
| aws | >= 6.13 |

## Providers

| Name | Version |
| ---- | ------- |
| aws | >= 6.13 |

## Modules

No modules.

## Resources

| Name | Type |
| ---- | ---- |
| [aws_cognito_managed_login_branding.web](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cognito_managed_login_branding) | resource |
| [aws_cognito_user_group.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cognito_user_group) | resource |
| [aws_cognito_user_pool.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cognito_user_pool) | resource |
| [aws_cognito_user_pool_client.web](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cognito_user_pool_client) | resource |
| [aws_cognito_user_pool_domain.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cognito_user_pool_domain) | resource |
| [aws_region.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/region) | data source |

## Inputs

| Name | Description | Type | Default | Required |
| ---- | ----------- | ---- | ------- | :------: |
| callback\_path | The path at which the web server takes a person back from the provider: `callbackPath` of `frontend/src/lib/session/cookies.ts`, which the unit reads, such as `/auth/callback`. | `string` | n/a | yes |
| deletion\_protection | Whether the user pool refuses to be deleted: `deletion_protection` of the `env.hcl` of the environment. Deleting the user pool deletes every person in it. | `bool` | `true` | no |
| domain\_prefix | The prefix of the domain of Amazon Cognito at which a person signs in, `<prefix>.auth.<Region>.amazoncognito.com`, such as `room-booking-stg-111111111111`. It is unique in the Region among all accounts, so the unit builds it from the name of the system, the environment, and the account. A project that wants a domain of its own, such as `id.example.com`, changes the module: [README](README.md#a-domain-of-your-own). | `string` | n/a | yes |
| environment | The name of the environment, such as `stg`. The user pool is named after it. | `string` | n/a | yes |
| groups | The groups of the user pool, which are the roles of a person, by name, each with what it allows, such as `{ staff = "The people who run the rooms." }`. Amazon Cognito writes the groups of a person into the claim `cognito:groups` of the ID token, and the web server reads the roles from it (`OIDC_ROLES_CLAIM`). A person gets a role when an operator adds the person to its group (`docs/guides/deploy.md`). | `map(string)` | `{}` | no |
| web\_origin | The origin of the site, at which the load balancer of the module web serves it, such as `https://stg.example.com`. The client allows the callback and the sign-out built from it, and the module hands it to the web tasks as `WEB_ORIGIN`, from which the server builds the same addresses, so the two cannot differ. | `string` | n/a | yes |

## Outputs

| Name | Description |
| ---- | ----------- |
| environment\_variables | The variables of the web tasks that name the provider, for `environment_variables` of the module web: `OIDC_ISSUER_URL`, the issuer of the user pool; `OIDC_CLIENT_ID`, the client of the web server; `OIDC_ROLES_CLAIM`, `cognito:groups`; `OIDC_SIGN_OUT_URL`, the sign-out of managed login with the client and the origin to come back to; and `WEB_ORIGIN`, the origin from which the client allows the callback and the sign-out. There is no `OIDC_CLIENT_SECRET`: the client is public. |
| user\_pool\_id | The ID of the user pool, with which an operator adds a person to a group: `aws cognito-idp admin-add-user-to-group --user-pool-id <ID> --username <email address> --group-name staff`. |
<!-- END_TF_DOCS -->
