import { copyFile, mkdir } from 'node:fs/promises';

const root = new URL('../', import.meta.url);
for (const name of ['LICENSE', 'NOTICE']) {
  await copyFile(new URL(name, root), new URL(`plugins/hakengaisya-evaluator/${name}`, root));
}
for (const relative of ['sdk/client.ts', 'src/contract.ts']) {
  const target = new URL(`plugins/hakengaisya-evaluator/runtime/${relative}`, root);
  await mkdir(new URL('./', target), { recursive: true });
  await copyFile(new URL(relative, root), target);
}
console.log('Built standalone recorder runtime from the local SDK and validation contract.');
