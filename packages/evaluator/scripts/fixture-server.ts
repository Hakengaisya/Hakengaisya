import { once } from 'node:events';
import type { Server } from 'node:net';

// Ephemeral ports can overlap the Fetch blocklist on Windows.
// https://fetch.spec.whatwg.org/#port-blocking
const restricted = new Set([
  1719, 1720, 1723, 2049, 3659, 4045, 4190, 5060, 5061, 6000, 6566, 6665, 6666, 6667, 6668, 6669,
  6679, 6697, 10080,
]);

export async function listenFixture(server: Server): Promise<string> {
  for (let attempt = 0; attempt < 16; attempt++) {
    server.listen(0, '127.0.0.1');
    await once(server, 'listening');
    const address = server.address();
    if (
      address &&
      typeof address !== 'string' &&
      address.port >= 1024 &&
      !restricted.has(address.port)
    ) {
      return `http://127.0.0.1:${address.port}`;
    }
    await server[Symbol.asyncDispose]();
  }
  throw new Error('No Fetch-compatible loopback port after 16 attempts');
}
