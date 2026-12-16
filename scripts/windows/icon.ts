import { readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { Resvg } from '@resvg/resvg-js';
import { Data, NtExecutable, NtExecutableResource, Resource } from 'resedit';

const sizes = [16, 20, 24, 32, 40, 48, 64, 96, 128, 256];

export function renderWindowsIcon(svg: string, outDir: string) {
  const source = readFileSync(svg);
  const file = new Data.IconFile();
  for (const size of sizes) {
    const image = new Resvg(source, { fitTo: { mode: 'width', value: size } }).render();
    if (image.width !== size || image.height !== size)
      throw new Error('Expected a square brand icon');
    const png = image.asPng();
    if (size === 128) writeFileSync(path.join(outDir, 'setup-logo.png'), png);
    const data = Data.RawIconItem.from(png, size, size, 32);
    file.icons.push({ data, planes: 1, bitCount: 32, width: size, height: size });
  }
  const ico = path.join(outDir, 'hakengaisya.ico');
  writeFileSync(ico, Buffer.from(file.generate()));
  return file;
}

export function buildWindowsIcon(svg: string, bin: string) {
  const file = renderWindowsIcon(svg, path.dirname(bin));
  const exe = NtExecutable.from(readFileSync(bin));
  const resources = NtExecutableResource.from(exe);
  // Go may reuse the previous executable. Rewriting an identical icon changes resource padding.
  const group = Resource.IconGroupEntry.fromEntries(resources.entries).find(
    (item) => item.id === 1 && item.lang === 1033,
  );
  const existing = group?.getIconItemsFromEntries(resources.entries);
  if (
    existing?.length === file.icons.length &&
    existing.every((entry, i) => {
      const icon = file.icons[i].data;
      return (
        entry.isRaw() &&
        icon.isRaw() &&
        (entry.width || 256) === icon.width &&
        (entry.height || 256) === icon.height &&
        entry.bitCount === icon.bitCount &&
        Buffer.from(entry.bin).equals(Buffer.from(icon.bin))
      );
    })
  ) {
    verifyWindowsIcon(bin);
    return;
  }
  Resource.IconGroupEntry.replaceIconsForResource(
    resources.entries,
    1,
    1033,
    file.icons.map((item) => item.data),
  );
  resources.outputResource(exe);
  writeFileSync(bin, Buffer.from(exe.generate()));
  verifyWindowsIcon(bin);
}

export function verifyWindowsIcon(bin: string) {
  const resources = NtExecutableResource.from(NtExecutable.from(readFileSync(bin)));
  const groups = Resource.IconGroupEntry.fromEntries(resources.entries);
  if (
    !groups.some((group) =>
      sizes.every((size) =>
        group.icons.some(
          (item) =>
            (item.width || 256) === size && (item.height || 256) === size && item.bitCount === 32,
        ),
      ),
    )
  ) {
    throw new Error(`Incomplete Windows icon resources in ${path.basename(bin)}`);
  }
}
