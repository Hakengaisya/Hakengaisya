import { readFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';

const buildTag = /^build-\d{8}-\d{6}-[0-9a-f]{7}$/;
type Release = { tagName: string; publishedAt: string; isLatest: boolean };

// Only consider builds named by this workflow, and require the fresh release in the index.
export function retiredBuilds(releases: Release[], published: string) {
  if (!buildTag.test(published) || !Array.isArray(releases))
    throw new Error('Expected the newly published build and a release list.');
  const builds = releases.filter(
    (item) => typeof item?.tagName === 'string' && buildTag.test(item.tagName),
  );
  const tags = new Set(builds.map((item) => item.tagName));
  if (
    tags.size !== builds.length ||
    !tags.has(published) ||
    builds.some(
      (item) =>
        !Number.isFinite(Date.parse(item.publishedAt)) ||
        item.isLatest !== (item.tagName === published),
    )
  )
    throw new Error('Cannot confirm the latest release. Skipping cleanup.');

  const previous = builds
    .filter((item) => item.tagName !== published)
    .sort((a, b) => Date.parse(b.publishedAt) - Date.parse(a.publishedAt));
  return previous.slice(4).map((item) => item.tagName);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const [file, published] = process.argv.slice(2);
  const tags = retiredBuilds(
    JSON.parse(readFileSync(file, 'utf8').replace(/^\uFEFF/, '')),
    published,
  );
  for (const tag of tags) process.stdout.write(`${tag}\n`);
}
