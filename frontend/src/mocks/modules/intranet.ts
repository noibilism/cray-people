import { http, HttpResponse } from 'msw';
import { PEOPLE } from './directory';

const API = '*/api/v1';

interface MockPost {
  id: string;
  kind: string;
  news_id?: string;
  title?: string;
  body: string;
  pinned?: boolean;
  category?: string;
  source?: string;
  author: { name: string; title?: string };
  published_at: string;
  reaction_count: number;
  reacted: boolean;
  comments: { id: string; author_name: string; body: string; created_at: string }[];
  poll?: {
    options: { id: string; label: string; votes: number }[];
    closes_at?: string;
    my_vote?: string | null;
  };
  cta?: { label: string; href: string };
  read_minutes?: number;
}

const now = Date.now();
const ago = (h: number) => new Date(now - h * 3_600_000).toISOString();

export const posts: MockPost[] = [
  {
    id: 'n-hmo',
    kind: 'announcement',
    news_id: 'n-hmo',
    title: 'Open enrolment for 2027 HMO closes 15 December',
    body: 'Pick a plan and add dependants. No action means your 2026 plan rolls over.',
    pinned: true,
    source: 'People and Culture',
    author: { name: 'Amina Okafor', title: 'Head of People' },
    published_at: ago(30),
    reaction_count: 24,
    reacted: false,
    comments: [],
    cta: { label: 'Choose a plan', href: '/benefits' },
  },
  {
    id: 'n-year',
    kind: 'news',
    news_id: 'n-year',
    category: 'Company news',
    title: 'Our year in numbers, and what 2027 holds',
    body: 'Thank you all for a record year. Settlement volume across the group is up 3.2x, and we now process into 22 African markets.\n\nNext year we put more of that on our own rails.',
    author: { name: 'Olusayo Adeyemi', title: 'Chief Executive Officer' },
    published_at: ago(6),
    reaction_count: 148,
    reacted: false,
    read_minutes: 4,
    comments: [
      {
        id: 'c1',
        author_name: 'Esi Adjei',
        body: 'Proud of this team. Compliance is ready for Q1.',
        created_at: ago(1),
      },
    ],
  },
  {
    id: 'p-party',
    kind: 'poll',
    title: 'Where should the year-end party be?',
    body: '',
    author: { name: 'Culture team' },
    published_at: ago(20),
    reaction_count: 9,
    reacted: false,
    comments: [],
    poll: {
      options: [
        { id: 'o1', label: 'Lekki beach house', votes: 52 },
        { id: 'o2', label: 'Rooftop, Victoria Island', votes: 31 },
        { id: 'o3', label: 'Office, with a caterer', votes: 17 },
      ],
      closes_at: new Date(now + 2 * 86_400_000).toISOString(),
      my_vote: null,
    },
  },
  {
    id: 'p-welcome',
    kind: 'post',
    body: 'Welcome to our 4 new joiners in Engineering and Compliance. Say hello at Friday lunch.',
    author: { name: 'Amina Okafor', title: 'Head of People' },
    published_at: ago(26),
    reaction_count: 62,
    reacted: false,
    comments: [],
  },
];

const err = (status: number, code: string, message: string, fields?: Record<string, string>) =>
  HttpResponse.json(
    { error: { code, message, details: fields ? { fields } : {}, request_id: 'req_mock_intra' } },
    { status },
  );

const feedItem = (p: MockPost) => ({
  ...p,
  comment_count: p.comments.length,
  comments: p.comments.slice(-3),
});

export const intranetHandlers = [
  http.get(`${API}/feed`, ({ request }) => {
    const u = new URL(request.url);
    const kind = u.searchParams.get('kind');
    const limit = Number(u.searchParams.get('limit') ?? 10);
    const start = Number(u.searchParams.get('cursor') ?? 0);
    const all = posts.filter(
      (p) => !kind || (kind === 'news' ? ['news', 'announcement'].includes(p.kind) : p.kind === kind),
    );
    const slice = all.slice(start, start + limit);
    return HttpResponse.json({
      data: slice.map(feedItem),
      page: { total: all.length, next_cursor: start + limit < all.length ? String(start + limit) : null },
      meta: { can_post: true },
    });
  }),
  http.post(`${API}/feed/posts`, async ({ request }) => {
    const b = (await request.json()) as { kind?: string; body?: string };
    if (!b.body?.trim()) return err(422, 'validation_failed', 'Write something first', { body: 'Required' });
    const p: MockPost = {
      id: `p-${posts.length + 1}`,
      kind: b.kind ?? 'post',
      body: b.body,
      author: { name: 'Tunde Bello', title: 'Software engineer' },
      published_at: new Date().toISOString(),
      reaction_count: 0,
      reacted: false,
      comments: [],
    };
    posts.unshift(p);
    return HttpResponse.json({ data: feedItem(p) }, { status: 201 });
  }),
  http.post(`${API}/feed/posts/:id/react`, ({ params }) => {
    const p = posts.find((x) => x.id === params.id);
    if (!p) return err(404, 'not_found', 'Post not found');
    p.reacted = !p.reacted;
    p.reaction_count += p.reacted ? 1 : -1;
    return HttpResponse.json({ reaction_count: p.reaction_count, reacted: p.reacted });
  }),
  http.post(`${API}/feed/posts/:id/comment`, async ({ params, request }) => {
    const p = posts.find((x) => x.id === params.id);
    if (!p) return err(404, 'not_found', 'Post not found');
    const b = (await request.json()) as { body?: string };
    if (!b.body?.trim()) return err(422, 'validation_failed', 'Write a comment first', { body: 'Required' });
    const c = {
      id: `c${Date.now()}`,
      author_name: 'Tunde Bello',
      body: b.body,
      created_at: new Date().toISOString(),
    };
    p.comments.push(c);
    return HttpResponse.json({ data: c }, { status: 201 });
  }),
  http.post(`${API}/feed/posts/:id/vote`, async ({ params, request }) => {
    const p = posts.find((x) => x.id === params.id);
    const b = (await request.json()) as { option_id?: string };
    if (!p?.poll) return err(404, 'not_found', 'Poll not found');
    const prev = p.poll.options.find((o) => o.id === p.poll?.my_vote);
    if (prev) prev.votes -= 1;
    const next = p.poll.options.find((o) => o.id === b.option_id);
    if (!next) return err(422, 'validation_failed', 'Unknown option');
    next.votes += 1;
    p.poll.my_vote = next.id;
    return new HttpResponse(null, { status: 204 });
  }),
  http.get(`${API}/feed/widgets`, () =>
    HttpResponse.json({
      data: {
        celebrations: [
          { id: 'p-ea', name: 'Esi Adjei', kind: 'birthday', label: 'Birthday, Friday' },
          { id: 'p-ce', name: 'Chidi Eze', kind: 'new_joiner', label: '1 month at Cray' },
          { id: 'p-wk', name: 'Wanjiru Kamau', kind: 'anniversary', label: '3 years, Sunday' },
        ],
        new_joiners: [
          { id: 'p-da', name: 'Daniel Asante', title: 'Backend engineer', location: 'Lagos' },
          { id: 'p-lo', name: 'Linda Osei', title: 'Compliance analyst', location: 'Accra' },
        ],
        out_today: [{ id: 'p-tb', name: 'Tunde Bello', label: 'Leave, to Fri' }],
        next_pay_date: '2026-12-25',
        leave_days_left: 14,
        tasks: [{ id: 'dev', title: 'Accept laptop CRY-LT-0418', due: '2026-12-03', href: '/devices' }],
      },
    }),
  ),
  http.get(`${API}/news/:id`, ({ params }) => {
    const p = posts.find((x) => x.id === params.id || x.news_id === params.id);
    if (!p || !p.news_id) return err(404, 'not_found', 'Article not found');
    return HttpResponse.json({
      data: {
        id: p.id,
        title: p.title,
        body: p.body,
        category: p.category,
        author: p.author,
        published_at: p.published_at,
        read_minutes: p.read_minutes,
        reaction_count: p.reaction_count,
        reacted: p.reacted,
        comment_count: p.comments.length,
        comments: p.comments,
      },
    });
  }),
  http.get(`${API}/search`, ({ request }) => {
    const q = (new URL(request.url).searchParams.get('q') ?? '').toLowerCase();
    if (!q) return HttpResponse.json({ data: { people: [], policies: [], courses: [], news: [] } });
    return HttpResponse.json({
      data: {
        people: PEOPLE.filter((p) => p.name.toLowerCase().includes(q))
          .slice(0, 5)
          .map((p) => ({ id: p.id, name: p.name, subtitle: `${p.title} · ${p.location}` })),
        policies: [{ id: 'pol-aml', title: 'Anti-money laundering policy' }].filter((p) =>
          p.title.toLowerCase().includes(q),
        ),
        courses: [{ id: 'course-aml', title: 'AML and CFT refresher' }].filter((c) =>
          c.title.toLowerCase().includes(q),
        ),
        news: posts
          .filter((p) => p.news_id && (p.title ?? '').toLowerCase().includes(q))
          .map((p) => ({ id: p.id, title: p.title })),
      },
    });
  }),
];
