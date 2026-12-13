import { type CompanyRequest, changeCompany } from '../lib/company.ts';

try {
  const request = (globalThis as typeof globalThis & { companyRequest: CompanyRequest })
    .companyRequest;
  process.stdout.write(JSON.stringify(changeCompany(request)));
} catch (error) {
  process.stdout.write(
    JSON.stringify({ error: error instanceof Error ? error.message : 'Invalid request' }),
  );
}
