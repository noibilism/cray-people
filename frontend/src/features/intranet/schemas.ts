import { z } from 'zod';
import { pageMetaSchema } from '@/lib/schemas';

const id = z.union([z.string(), z.number()]).transform(String);

export const authorSchema = z.object({
  id: id.nullish(),
  name: z.string(),
  title: z.string().nullish(),
  avatar_url: z.string().nullish(),
});

export const commentSchema = z
  .object({
    id,
    body: z.string(),
    created_at: z.string().nullish(),
    author: authorSchema.nullish(),
    author_name: z.string().nullish(),
    author_avatar_url: z.string().nullish(),
  })
  .transform((c) => ({
    id: c.id,
    body: c.body,
    created_at: c.created_at ?? null,
    author_name: c.author?.name ?? c.author_name ?? 'Colleague',
    author_avatar_url: c.author?.avatar_url ?? c.author_avatar_url ?? null,
  }));
export type FeedComment = z.infer<typeof commentSchema>;

export const pollSchema = z.object({
  options: z.array(z.object({ id, label: z.string(), votes: z.number().default(0) })).default([]),
  closes_at: z.string().nullish(),
  my_vote: id.nullish(),
});
export type Poll = z.infer<typeof pollSchema>;

export const feedItemSchema = z
  .object({
    id,
    kind: z.string().nullish(),
    title: z.string().nullish(),
    body: z.string().nullish(),
    summary: z.string().nullish(),
    category: z.string().nullish(),
    pinned: z.boolean().default(false),
    author: authorSchema.nullish(),
    author_name: z.string().nullish(),
    author_title: z.string().nullish(),
    source: z.string().nullish(),
    published_at: z.string().nullish(),
    created_at: z.string().nullish(),
    news_id: id.nullish(),
    reaction_count: z.number().default(0),
    reacted: z.boolean().default(false),
    comment_count: z.number().default(0),
    comments: z.array(commentSchema).default([]),
    poll: pollSchema.nullish(),
    cta: z.object({ label: z.string(), href: z.string() }).nullish(),
    read_minutes: z.number().nullish(),
  })
  .transform((p) => ({
    ...p,
    // The content module serves published news (title and summary, no kind): treat a titled post as news.
    kind: p.kind ?? (p.title ? 'news' : 'post'),
    body: p.body || p.summary || '',
    author: p.author ?? (p.author_name ? { name: p.author_name, title: p.author_title ?? null } : null),
    at: p.published_at ?? p.created_at ?? null,
  }));
export type FeedItem = z.infer<typeof feedItemSchema>;

export const feedPageSchema = z.object({
  data: z.array(feedItemSchema),
  page: pageMetaSchema.default({}),
  meta: z.object({ can_post: z.boolean().optional() }).nullish(),
});

export const newsDetailSchema = z
  .object({
    id,
    title: z.string(),
    body: z.string().nullish(),
    summary: z.string().nullish(),
    category: z.string().nullish(),
    pinned: z.boolean().optional(),
    author: authorSchema.nullish(),
    author_name: z.string().nullish(),
    author_title: z.string().nullish(),
    published_at: z.string().nullish(),
    read_minutes: z.number().nullish(),
    reaction_count: z.number().default(0),
    reacted: z.boolean().default(false),
    comment_count: z.number().default(0),
    comments: z.array(commentSchema).default([]),
  })
  .transform((n) => ({
    ...n,
    body: n.body || n.summary || '',
    author: n.author ?? (n.author_name ? { name: n.author_name, title: n.author_title ?? null } : null),
  }));
export type NewsDetail = z.infer<typeof newsDetailSchema>;

const celebration = z.object({
  id,
  name: z.string(),
  kind: z.string().default('birthday'),
  label: z.string(),
  avatar_url: z.string().nullish(),
});
export const widgetsSchema = z.object({
  celebrations: z.array(celebration).default([]),
  new_joiners: z
    .array(
      z.object({
        id,
        name: z.string(),
        title: z.string().nullish(),
        location: z.string().nullish(),
        avatar_url: z.string().nullish(),
      }),
    )
    .default([]),
  out_today: z
    .array(z.object({ id, name: z.string(), label: z.string(), avatar_url: z.string().nullish() }))
    .default([]),
  tasks: z
    .array(
      z.object({
        id,
        title: z.string(),
        due: z.string().nullish(),
        href: z.string().nullish(),
      }),
    )
    .default([]),
  quick_links: z.array(z.object({ label: z.string(), href: z.string() })).nullish(),
  next_pay_date: z.string().nullish(),
  leave_days_left: z.number().nullish(),
});
export type Widgets = z.infer<typeof widgetsSchema>;
export type Celebration = z.infer<typeof celebration>;

export const notificationSchema = z.object({
  id,
  title: z.string(),
  body: z.string().nullish(),
  href: z.string().nullish(),
  read: z.boolean().default(false),
  created_at: z.string(),
});
export type Notification = z.infer<typeof notificationSchema>;

const searchItem = z
  .object({
    id,
    title: z.string().nullish(),
    name: z.string().nullish(),
    subtitle: z.string().nullish(),
    type: z.string().nullish(),
    href: z.string().nullish(),
  })
  .transform((i) => ({
    id: i.id,
    title: i.title ?? i.name ?? '',
    subtitle: i.subtitle ?? null,
    type: i.type ?? null,
    href: i.href ?? null,
  }));
export type SearchItem = z.infer<typeof searchItem>;

export const SEARCH_GROUPS = ['people', 'policies', 'courses', 'news'] as const;
export type SearchGroupKey = (typeof SEARCH_GROUPS)[number];
export type SearchResults = Record<SearchGroupKey, SearchItem[]>;

const grouped = z.object({
  people: z.array(searchItem).default([]),
  policies: z.array(searchItem).default([]),
  courses: z.array(searchItem).default([]),
  news: z.array(searchItem).default([]),
});

/** Accepts {data:[{type,...}]}, {data:{people,...}} or {people,...}. */
export const searchResponseSchema: z.ZodType<SearchResults> = z.union([
  z.object({ data: z.array(searchItem) }).transform((r) => {
    const out: SearchResults = { people: [], policies: [], courses: [], news: [] };
    for (const it of r.data) {
      const t = (it.type ?? '').replace(/s$/, '');
      const key: SearchGroupKey | null =
        t === 'person' || t === 'people' || t === 'employee'
          ? 'people'
          : t === 'polic' || t === 'policy' || t === 'policie'
            ? 'policies'
            : t === 'course'
              ? 'courses'
              : t === 'new' || t === 'news' || t === 'article'
                ? 'news'
                : null;
      if (key) out[key].push(it);
    }
    return out;
  }),
  z.object({ data: grouped }).transform((r) => r.data),
  grouped,
]) as unknown as z.ZodType<SearchResults>;
