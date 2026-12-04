import { http, HttpResponse } from 'msw';

const API = '*/api/v1';

export const profileState = {
  profile: {
    id: 'e-tunde',
    employee_number: 'CRY-0231',
    name: 'Tunde Bello',
    legal_name: 'Tunde Adewale Bello',
    email: 'tunde.bello@cray.test',
    phone: '+234 801 000 0000',
    date_of_birth: '1991-03-14',
    address: 'Lekki Phase 1, Lagos',
    emergency_contact_name: 'Ama Bello',
    emergency_contact_relationship: 'spouse',
    title: 'Operations Associate',
    department: 'Operations',
    entity: 'ERL Payments',
    location: 'Lagos',
    country: 'Nigeria',
    grade: 'L3',
    manager_name: 'Wanjiru Kamau',
    start_date: '2026-07-15',
    probation_ends: '2027-01-14',
    gender: 'male',
    marital_status: 'single',
    nationality: 'NG',
    state_of_origin: 'Ogun',
    lga: 'Abeokuta South',
    alternate_phone: '+234 802 000 0001',
    city: 'Lagos',
    state: 'Lagos',
    country_of_residence: 'NG',
    next_of_kin_name: 'Ada Bello',
    next_of_kin_relationship: 'Sister',
    next_of_kin_phone: '+234 802 000 0002',
    next_of_kin_address: '12 Allen Avenue, Ikeja',
  } as Record<string, unknown>,
  documents: [
    { id: 'd1', name: 'Employment contract', type: 'Contract', status: 'Signed' },
    { id: 'd2', name: 'Government ID', type: 'Government ID', status: 'Verified', expires_at: '2031-02-12' },
  ] as Record<string, unknown>[],
  requests: [] as Record<string, unknown>[],
};

const bad = (status: number, code: string, message: string, fields?: Record<string, string>) =>
  HttpResponse.json(
    { error: { code, message, details: fields ? { fields } : {}, request_id: 'req_mock_prof' } },
    { status },
  );

export const profileHandlers = [
  http.get(`${API}/me/profile`, () => HttpResponse.json({ data: profileState.profile })),
  http.patch(`${API}/me/profile`, async ({ request }) => {
    const b = (await request.json()) as Record<string, unknown>;
    if (typeof b.phone === 'string' && b.phone.length > 0 && !/^[+\d][\d\s()-]{5,}$/.test(b.phone))
      return bad(422, 'validation_failed', 'Check the highlighted fields', {
        phone: 'Not a valid phone number',
      });
    if (typeof b.phone === 'string') profileState.profile.phone = b.phone;
    return HttpResponse.json({ data: profileState.profile });
  }),
  http.get(`${API}/me/documents`, () =>
    HttpResponse.json({ data: profileState.documents, page: { total: profileState.documents.length } }),
  ),
  http.post(`${API}/me/documents`, async ({ request }) => {
    const fd = await request.formData();
    const f = fd.get('file');
    const doc = {
      id: `d${profileState.documents.length + 1}`,
      name: f instanceof File ? f.name : 'Document',
      type: String(fd.get('type') ?? 'other'),
      status: 'Pending review',
    };
    profileState.documents.push(doc);
    return HttpResponse.json({ data: doc }, { status: 201 });
  }),
  http.get(`${API}/me/bank`, () =>
    HttpResponse.json({
      data: { bank_name: 'Access Bank', account_name: 'Tunde A Bello', account_number_masked: '****4821' },
    }),
  ),
  http.get(`${API}/me/change-requests`, () =>
    HttpResponse.json({ data: profileState.requests, page: { total: profileState.requests.length } }),
  ),
  http.post(`${API}/me/change-requests`, async ({ request }) => {
    const b = (await request.json()) as { field?: string; value?: string };
    if (!b.field || !b.value) return bad(422, 'validation_failed', 'Invalid', { value: 'Required' });
    // blood group and genotype are HR only: the API refuses them as change request fields
    if (b.field === 'blood_group' || b.field === 'genotype')
      return bad(422, 'validation_failed', 'Check the highlighted fields', {
        field: 'is not a field that can be changed by request',
      });
    if (b.field === 'gender' && !['male', 'female', 'other', 'prefer_not_to_say'].includes(b.value))
      return bad(422, 'validation_failed', 'Check the highlighted fields', { value: 'is not an allowed gender' });
    const cr = {
      id: `cr${profileState.requests.length + 1}`,
      field: b.field,
      new_value: b.value,
      status: 'pending',
      created_at: new Date().toISOString(),
    };
    profileState.requests.push(cr);
    return HttpResponse.json({ data: cr }, { status: 201 });
  }),
];
