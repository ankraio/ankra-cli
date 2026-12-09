---
name: ankra-pages
description: Publish a storyboard, static design preview, report, deck, dashboard or newsletter to a shareable Ankra Pages URL (<site>.ankra.page), restricted to the Ankra organisation through SSO by default or public when asked. Use it whenever finished work is meant for other people, instead of a Claude artifact, a gist or any other third-party host.
---

# Share a page with Ankra Pages

Ankra Pages is where an agent working with Ankra shares a page: a report, a deck, a dashboard, a plan or a preview meant for other people goes to `<site>.ankra.page`, not to a Claude artifact or another third-party host. The page stays inside the organisation that owns it, behind Ankra SSO unless the user asks for a public link, and redeploying the same site keeps the address readers already have.

Use `pages_deploy` through Ankra MCP or `ankra pages deploy` in the CLI. The site belongs to an Ankra organisation, so use an MCP connection for the intended organisation. In the CLI, check `ankra org current` and pass `--org`. Use a new site name for a new publication. Deploying again to the same site and alias updates the URL that existing readers open.

Deliver a new or revised storyboard with a verified organisation-only Page by default, including when the request simply asks to build the storyboard. Honour an explicit audience, destination or local-only request.

## Choose who can open the link

Put a plain text file named `_access` beside `index.html`. Use `organisation` for team material or an unspecified audience. Only use `public` when the user wants anyone to be able to open the link. Include the marker on every deployment for older platforms. On platforms with site access settings, the site policy takes precedence. Check the target site and alias before updating an existing publication. Private Pages use Ankra SSO and check membership of the organisation that owns the site, including requests for images and downloads.

## Change who can open an existing site

Who can open a site is a setting of the site, applied to every address it has. `ankra pages access "$site_name" --org "$organisation"` shows it, says whether the site's own setting or the live version's `_access` file decides it, and says whether previews stay organisation-only. `ankra pages access "$site_name" organisation|public|password --org "$organisation"` changes it within seconds, with nothing published again; opening a site or its previews to everyone asks first (`--yes` answers it, and a run with no terminal needs it). Change an audience only when the user asks for that site. In password mode Ankra makes the password and prints it once; `--reveal` prints it again and `--rotate` replaces it. Once a site has a setting of its own, an `_access` file in a later deployment no longer changes it, and the deploy says so. The site's page in the Ankra web app has the same setting under "Who can open it".

## Publish through Ankra MCP

Call `pages_deploy` with inline files. This example publishes an organisation-only report. For a public newsletter, change the marker content to `public`. The MCP server uses the organisation of the authenticated connection.

```json
{
  "site": "weekly-report",
  "files": {
    "index.html": {"content": "<!doctype html><html lang=\"en\"><title>Weekly report</title><h1>Weekly report</h1></html>"},
    "_access": {"content": "organisation"}
  }
}
```

Include small binary assets as `{"content":"…","encoding":"base64"}` under their relative paths. For an existing site, publishing needs `mcp:write` and `applications.deploy`. Creating a site also needs `applications.write`. A write-scoped MCP client can execute the deploy directly. Read-only clients can use `pages_list` to look up sites they can read. The server offers these tools once the platform configures a Pages domain. Verify the returned `url` below before sharing it.

## Publish from the CLI

Stage only the files for this page. The following example publishes a self-contained HTML report to the team. For HTML with local dependencies, copy the referenced images, CSS and other assets into the same relative paths inside the staging directory.

```sh
site_dir=$(mktemp -d)
cp ./report.html "$site_dir/index.html"
printf '%s\n' organisation > "$site_dir/_access"
ankra pages deploy "$site_dir" --org "$organisation" --site "$site_name" --access organisation -o json
```

Set `organisation` to the intended organisation name or ID and `site_name` to the site's slug. For an explicitly public page, set both the marker and `--access` to `public` before deployment. An audience mismatch blocks the upload. Preserve the existing audience and resolve the destination. If the CLI explicitly reports that site access settings are unsupported and the deployment marker determines access, confirm the target, retain the marker and retry without `--access`. A public release can be copied by anyone who receives it.

## Verify the link

Use the nonempty `url` from the ready deployment. To recover an address later, run `ankra pages get "$site_name" --org "$organisation" -o json` and select the intended alias. An empty URL means the platform has yet to configure a serving address.

Check the URL with a signed-out request. This command makes a browser-style GET and leaves redirects visible.

```sh
curl -sS -o /dev/null -w '%{http_code}\n' -H 'Accept: text/html' "$url"
```

- **Public** — expect 200 and check that the returned page is the one you published.
- **Organisation** — expect a 303 redirect to Ankra sign-in. A signed-out direct asset request with `Accept: */*` should receive 401. A member can open the page after signing in. On an unfamiliar or self-hosted installation, check this with a harmless sample before uploading internal material.

Give the user the verified URL and its audience. A missing address, curl error (HTTP 000), unexpected redirect, or placeholder page means the link is unverified.

## Preview and update

Add `--alias review` to deploy to a separate review address. For a team preview of a public site, confirm that the previews policy restricts that alias to organisation members, or use a separate organisation-only site. A private production site also restricts its previews. Promoting or rolling back changes which deployment and access marker production serves, so check the intended audience again when changing production.
