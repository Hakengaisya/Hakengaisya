import { type CompanyRequest, changeCompany, nextCompanyWork } from '../lib/company.ts';

try {
  const request = (globalThis as typeof globalThis & { companyRequest: CompanyRequest })
    .companyRequest;
  const response =
    'inbox' in request && request.inbox === true
      ? { inbox: nextCompanyWork(request) }
      : changeCompany(request);
  process.stdout.write(JSON.stringify(response));
} catch (error) {
  process.stdout.write(
    JSON.stringify({ error: error instanceof Error ? error.message : 'Invalid request' }),
  );
}
