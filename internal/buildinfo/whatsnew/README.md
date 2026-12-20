# Sandbox release notes

Edit `docs/releases/whats-new.md` in the same change as the feature it describes.
Write three to six short bullets in plain language. Say what changed, who can
use it and anything they need to do. GitHub adds the pull request links.

The image builder adds `current.md` here in the source archive when the main
push changes those bullets, even across several commits. A hotfix compares
its tagged commit with its first parent. The builder uses the actual CI
release number or hotfix tag. Leave this directory as it is in the checkout.

If a build fails, retry that run to ship its notes. A later push needs its
own changes to the bullets. A notes-only correction triggers a new build.
