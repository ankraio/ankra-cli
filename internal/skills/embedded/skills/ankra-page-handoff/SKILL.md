---
name: ankra-page-handoff
description: Publish a verified Ankra Page as the default handoff when creating or revising a storyboard or static design preview, even when the user simply asks to build it. Also use when explicitly asked for an ankra.page.
---

# Deliver an Ankra Page

For a new storyboard, create a dedicated Ankra Pages site. For a revision, update the same storyboard URL when its site and alias are known. Honour explicit local-only, audience and hosting instructions.

Use the `ankra-pages` skill for CLI and MCP details when installed. Check `ankra org current` against the intended owner and pass `--org` explicitly. If the CLI and portal selections differ, use the established owner of the design previews or clarify which team should receive the page. Check for an existing publication before choosing a new slug. If a slug belongs to another deliverable, choose a fresh one.

Stage the reader-facing static build, including the assets it references. For a PDF-only storyboard, provide a small HTML entry point linking to the PDF. For an application with a backend, publish the working static experience or a walkthrough and identify features that require the self-hosted runtime.

Use organisation access by default. Write `organisation` to the staging root's `_access` file and pass `--access organisation` on deployment. Use public access only on an explicit request. If the CLI reports a conflicting site audience, preserve it and resolve the target before uploading.

```sh
ankra pages deploy "$stage" --org "$organisation" --site "$site" --access "$audience" -o json
```

On an older platform, the CLI can explicitly report that site access settings are unsupported and the root `_access` file controls each deployment. In that case, confirm the target site and alias, keep the access marker in the staged build, and deploy without the `--access` flag. This fallback applies only to the unsupported-feature response.

Use the ready deployment's returned URL. Check the actual entry route and a representative asset. For an organisation-only Page, verify that a signed-out HTML request redirects to Ankra sign-in and that a signed-out asset request is denied. For a public Page, check the page identity and asset response. Return the verified link, audience and any static-preview limitation. If a deployment result is ambiguous, look up the site and alias before retrying.
