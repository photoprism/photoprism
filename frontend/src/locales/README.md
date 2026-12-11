## Frontend Translations

PhotoPrism uses [gettext](https://en.wikipedia.org/wiki/Gettext) for localizing frontend and backend.
It's one of the most widely adopted standards for translating user interfaces.
 
Human-readable messages like `File not found` are used as ids for finding matching translations, 
and used as defaults whenever there is no translation available.

Messages may optionally contain placeholders, like `%{n} files found`, for numbers and 
other variables.

We strongly recommend [Poedit](https://poedit.net/download) for creating and updating translations.
Download is free for Mac, Windows, and Linux.
Its source code can be obtained on [GitHub](https://github.com/vslavik/poedit).

`*.po` files contain localized messages for each 
[language](https://www.gnu.org/software/gettext/manual/html_node/Usual-Language-Codes.html) identified 
by their [locale](https://www.gnu.org/software/gettext/manual/html_node/Locale-Names.html),
for example `de.po` for German and `pt_BR.po` for Brazilian Portuguese.
You can open, edit, and save them with Poedit to update existing translations. 

To add a new translation, open `translations.pot`, click on "Create New Translation" at the bottom and select
the language. Now you can start translating. 
When done, save your translation as `*.po` file using the [locale](https://www.gnu.org/software/gettext/manual/html_node/Locale-Names.html) as name.
In addition, the new language needs to be added to `Options` in `/frontend/src/locales.js`.

Poedit also saves a binary `*.mo` (machine object) file next to each `*.po` file; the frontend does not use it,
and git ignores it. The compiled `*.json` files are not required for pull requests and often cause merge conflicts.
Maintainers recompile them with `npm run gettext-compile`, and `make gettext-lint` reports JSON files that no longer
match their `*.po` files.

If you have a working development environment in place:

Running `npm run gettext-compile` in the `frontend` directory compiles existing translations into `*.json` files that
can be imported by the frontend.

Now start a frontend build using `npm run build` or keep 

```
npm run watch
```

running in the background to automatically recompile JS and CSS whenever there
are changes. Lastly, make sure `photoprism` is running and open the Web UI in a supported browser. Changing 
the language in Settings automatically triggers a reload.

To extract new or changed text needing translation from `*.js` and `*.vue` source code, run

```bash
make gettext-extract
```

in the repository root. This updates `frontend/src/locales/translations.pot` and automatically scans
`frontend/src` plus available private frontend overlays in `plus/frontend`, `pro/frontend`, and
`portal/frontend`.

If you only want to scan Community Edition files, you can still run:

```bash
cd frontend && npm run gettext-extract
```

Apply changes to existing translations by clicking on "Catalogue" > "Update from POT File..." 
in the Poedit app menu.
