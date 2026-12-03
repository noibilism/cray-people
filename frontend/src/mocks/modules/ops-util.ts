import { HttpResponse } from 'msw';

export const API = '*/api/v1';

export const mockErr = (
  status: number,
  code: string,
  message: string,
  details: Record<string, unknown> = {},
) =>
  HttpResponse.json(
    { error: { code, message, details, request_id: `req_mock_${Math.random().toString(36).slice(2, 8)}` } },
    { status },
  );

export const mockPage = <T>(data: T[], total = data.length) =>
  HttpResponse.json({ data, page: { total, next_cursor: null } });

let seq = 1000;
export const mockId = (prefix: string) => `${prefix}-${++seq}`;
