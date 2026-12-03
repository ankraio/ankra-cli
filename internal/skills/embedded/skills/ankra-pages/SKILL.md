---
name: ankra-pages
description: Publish a single HTML page or static folder to a shareable Ankra Pages URL. Use for newsletters, reports, and previews when someone asks for a public link or a link restricted to their Ankra organisation through SSO.
---

# Share a page with Ankra Pages

Use `ankra pages deploy`. The site belongs to an Ankra organisation, so check `ankra org current` and pass the intended organisation with `--org`. Use a new site name for a new publication. Deploying again to the same site and alias updates the URL that existing readers open.

## Choose who can open the link

Put a plain text file named `_access` beside `index.html`. Use `organisation` for team material or an unspecified audience. Only use `public` when the user wants anyone to be able to open the link. Include the marker on every deployment. Private Pages use Ankra SSO and check membership of the organisation that owns the site, including requests for images and downloads.

Stage only the files for this page. The following example publishes a self-contained HTML report to the team. For HTML with local dependencies, copy the referenced images, CSS and other assets into the same relative paths inside the staging directory.

```sh
site_dir=$(mktemp -d)
cp ./report.html "$site_dir/index.html"
printf '%s\n' organisation > "$site_dir/_access"
ankra pages deploy "$site_dir" --org "$organisation" --site "$site_name" -o json
```

Set `organisation` to the intended organisation name or ID and `site_name` to the site's slug. For an explicitly public page, write `public` to the marker **before** running the deploy command. A public release can be copied by anyone who receives it.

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

Add `--alias review` to deploy to a separate review address. Use `organisation` on a team preview of a public site. A private production site also restricts its previews. Promoting or rolling back changes which deployment and access marker production serves, so check the intended audience again when changing production.
