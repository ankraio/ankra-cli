---
name: ankra-one-click-deploy
description: Give an app a one-click install - a "Deploy on Ankra" button or link that installs it on the visitor's playground or their own cluster, from a `.ankra/deploy.yaml` that names a public stack profile version or the repository's manifests. Covers publishing a running stack as a public profile, writing the deploy file, its inputs and generated passwords, the built-in variables that make one install fit any cluster, testing the link as a visitor, and shipping a new version. Use when the user asks for a 1-click deploy or install link, a Deploy on Ankra button, `.ankra/deploy.yaml`, a `/next/deploy?repo=` link, or wants other people to install their app or stack profile.
---

# One-click install on Ankra

The result is a link:

```
https://platform.ankra.app/next/deploy?repo=<owner>/<name>
```

Whoever opens it signs in, fills in only what has no default, and presses **Deploy**. Ankra installs
the app on their playground (ordering one if they have none) or on a cluster they pick. The link works
because the repository has `.ankra/deploy.yaml` on its default branch. Nothing is built in the
visitor's account, so every image must already be published.

## Recommended path

1. Run the app as a stack on one of your clusters until it works (`ankra-stacks-addons`).
2. Remove everything that only fits that cluster (section 1).
3. Publish the stack as a public stack profile (section 2) and name that version in
   `.ankra/deploy.yaml` (section 3).
4. Put the button in the README, then open the link as a visitor and install it (section 5).

Making a profile public and pushing to a public repository show the app to everyone. Ask the user
before each of them, and name exactly what becomes public.

**Profile or manifests?** A deploy file has `spec.profile` or `spec.stack`, never both.

| Use | When |
|-----|------|
| `spec.profile` (default) | The app runs on a cluster already, needs add-ons, or offers choices. Versions can be deprecated and rolled out. |
| `spec.stack` | A small app that is only Kubernetes manifests, kept in the same repository. |

## 1. Make the stack fit any cluster

Use the built-in variables in place of fixed names. Ankra fills them in for the cluster that the
visitor picks. They are lowercase: `${{ ankra.INGRESS_CLASS }}` is an ordinary variable.

| Variable | Use it for |
|----------|------------|
| `${{ ankra.cluster_domain }}` | the public hostname |
| `${{ ankra.ingress_class }}` | `ingressClassName` |
| `${{ ankra.cluster_issuer }}` | the `cert-manager.io/cluster-issuer` annotation |
| `${{ ankra.storage_class }}` | a claim that must name a class; leave the field out to get the default |
| `${{ ankra.stack_name }}` | names that must differ when the app is installed twice |

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: shop
  namespace: shop
  annotations:
    cert-manager.io/cluster-issuer: ${{ ankra.cluster_issuer }}
spec:
  ingressClassName: ${{ ankra.ingress_class }}
  tls:
    - hosts: ["shop.${{ ankra.cluster_domain }}"]
      secretName: shop-tls
  rules:
    - host: shop.${{ ankra.cluster_domain }}
      http:
        paths:
          - path: /
            pathType: Prefix
            backend: {service: {name: shop, port: {number: 80}}}
```

Check before publishing:

- Images are pinned by digest and can be pulled with no credentials. The visitor has none of yours.
- The stack creates its own namespaces, and each member names its `parents`: namespace, then Secret and
  claim, then Deployment, then Service, then Ingress.
- Requests fit a small playground. `ankra cluster playground plans` lists the sizes.
- Nothing needs a cluster administrator afterwards, such as a node label or a manual DNS record.
- No secret value is in a manifest, a default or the repository.

## 2. Publish the profile

```bash
ankra org current                                   # the organisation that will be shown as publisher
ankra stack-profiles drafts create --name shop --source-cluster <cluster> --source-stack shop
ankra stack-profiles drafts get <draft-id>          # the parameters it found
ankra stack-profiles drafts annotate --help         # title, description, default and required per input
ankra stack-profiles drafts annotate <draft-id> --app-url 'https://shop.${{ ankra.cluster_domain }}'   # must match the Ingress host
ankra stack-profiles drafts validate <draft-id>
ankra stack-profiles drafts publish <draft-id>
ankra stack-profiles contents shop 1                # read what strangers will see
ankra stack-profiles update shop --visibility public    # ask the user first
ankra stack-profiles get shop -o json               # the profile's ID, for the deploy file
```

- Keep the form short. Give every parameter a default unless only the visitor can know it, such as
  their API key.
- Offer choices as an option set that moves several inputs together (`ankra-stack-profiles`), not as
  free text.
- Credentials are secret parameters (`ankra-stack-profiles` shows how a captured Secret becomes one).
  A required secret parameter whose name or title contains
  `password` is filled with a random value that the visitor can reveal and copy.
- Read `contents` for company names, internal hostnames and keys before the profile becomes public.

## 3. Write `.ankra/deploy.yaml`

With a profile:

```yaml
apiVersion: ankra.io/v1
kind: Deploy
metadata:
  name: shop                    # the stack name: lowercase, at most 53 characters
  description: One line shown under the name.
spec:
  url: https://shop.${{ ankra.cluster_domain }}   # must match the Ingress host
  profile:
    organisation: <publisher slug or ID>
    id: <profile ID>
    version: 1                  # pinned: raise it when a new version is proven
```

With manifests from the repository:

```yaml
apiVersion: ankra.io/v1
kind: Deploy
metadata:
  name: shop
spec:
  url: https://shop.${{ ankra.cluster_domain }}
  inputs:
    - name: API_KEY             # manifests read it as ${{ ankra.API_KEY }}
      label: API key
      secret: true
      required: true
    - name: ADMIN_PASSWORD
      label: Administrator password
      description: Sign in as admin with this password.   # say how to sign in: it is shown after the deploy
      secret: true
      required: true
      generate: true            # a random value, for secret inputs only; it takes no default
    - name: LOG_LEVEL
      label: Log level
      default: info
  stack:
    variables:
      IMAGE: ghcr.io/<owner>/shop@sha256:<digest>
    manifests:
      - name: namespace-shop
        from_file: deploy/namespace.yaml      # from the repository root
        parents: []
      - name: deployment-shop
        from_file: deploy/deployment.yaml
        parents:
          - {name: namespace-shop, kind: manifest}
```

The file is read strictly: an unknown key, a parent that is not in the file, or `inputs` next to
`profile` is refused. Input names use capitals, digits and underscores. Limits: 30 inputs,
60 manifests, 256 KiB for one file and 2 MiB in all. `spec.stack` takes manifests only, so an app that
needs a Helm add-on uses a profile.

## 4. Add the button

```markdown
[![Deploy on Ankra](https://platform.ankra.app/deploy-on-ankra.svg)](https://platform.ankra.app/next/deploy?repo=<owner>/<name>)
```

`&ref=<branch, tag or commit>` installs something other than the default branch, which is how to test a
branch before it merges. The repository must be public on GitHub, unless the visitor's organisation
reaches it through its GitHub App. For colleagues only, no repository is needed: **Copy deploy link** on
the profile's page gives a link that works inside the organisation.

## 5. Test it as a visitor

Do not hand over a link that nobody has installed from.

1. Open the link with `&ref=<branch>`. It must show the app with no refusal, and ask only for what the
   visitor has to supply.
2. Deploy to a playground or a spare cluster, never to the cluster that the stack was captured from:
   it already has everything the app could be missing. Deploying creates real resources, so ask first.
3. Check the install, then the address:

   ```bash
   ankra cluster stacks list shop --cluster <cluster>
   ankra cluster get pods -n shop --cluster <cluster>
   ankra cluster get ingresses -n shop --cluster <cluster>
   curl -4 -sS -o /dev/null -w '%{http_code}\n' https://shop.<cluster domain>/
   ```

   `ankra cluster domain <cluster>` prints the domain. A new address needs a minute or two for DNS and its
   certificate. "Deployed" in Ankra means the objects were accepted, not that the address answers.
4. Sign in with the generated password, and use the app once.
5. Merge, then open the link again without `&ref=`.

| What you see | Likely cause |
|--------------|--------------|
| "not valid YAML", or a sentence naming a field | The deploy file breaks the format in section 3. |
| The profile is refused | It is not public, or the version is unpublished or deprecated. |
| `ImagePullBackOff` | The image is private or the digest is wrong. |
| A literal `${{ ankra.… }}` in the live object | A typo, or the cluster has two classes or issuers and no default. Set a cluster variable of that name. |
| The address answers with `curl -6` but not `curl -4` | The cluster's load balancer has only an IPv6 address. On an Ankra Cloud cluster, annotate the Ingress with `external-dns.alpha.kubernetes.io/webhook-ankra-cloud-proxied: "true"`. Do not do this when the app itself redirects HTTP to HTTPS. |
| A certificate warning | The certificate is still being issued, or DNS does not reach the cluster (`ankra-domains-dns`). |

## 6. Ship a new version

```bash
ankra stack-profiles drafts create --profile shop   # change it, validate, publish version 2
```

Install version 2 from a branch whose deploy file says `version: 2`, then merge. The button installs
version 1 until that merge. Withdraw a broken version with
`ankra stack-profiles deprecate shop 1`, after the deploy file has moved off it: a link that names a
deprecated version is refused. With `spec.stack`, the next commit on the default branch is the new
version.

## Hand-over

Give the user the install link, the README button, the profile and version it installs, what the form
asks for, and the cluster you installed it on with its address and the answer you got. Say so plainly if
a step was not tested.

## Related skills

- `ankra-stack-profiles` - parameters, option sets, versions and sharing.
- `ankra-stacks-addons` - building the stack and its order.
- `ankra-domains-dns` - the address and its certificate.
- `ankra-ship` - building and publishing the image that the install uses.
- `ankra-troubleshooting` - an install that does not come up.

The public guide is https://docs.ankra.ai/guides/deploy-on-ankra-button.
