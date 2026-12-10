import { z } from 'zod';

// Configure jitless BEFORE dynamically importing generated schemas, because Zod v4
// captures globalConfig.jitless at schema construction time.
z.config({ jitless: true });

const { UserSchema: UserZodV4Schema, CategorySchema: CategoryZodV4Schema } = await import(
  '../gen/user_zod_v4.type.js'
);
const {
  DocumentSchema,
  EventSchema,
  NotificationSchema,
  Priority,
  PrioritySchema,
  TreeNodeSchema,
} = await import('../gen/complex_zod_v4.type.js');

const userOk = UserZodV4Schema.safeParse({
  displayName: 'CSP User',
  email: 'csp@example.com',
  roles: ['viewer'],
  createdAt: '2026-12-09T10:00:00+02:00',
});
const userBad = UserZodV4Schema.safeParse({
  displayName: 'CSP User',
  email: 'not-an-email',
  roles: ['viewer'],
});
const catOk = CategoryZodV4Schema.safeParse({
  name: 'root',
  children: [{ name: 'leaf', children: [] }],
});
const catBad = CategoryZodV4Schema.safeParse({
  name: 'root',
  unknownKey: 1,
  children: [],
});
const docOk = DocumentSchema.safeParse({
  id: 'doc-csp',
  extension: { '@type': 'type.googleapis.com/example.Ext', nested: 'ok' },
});
const docMissingType = DocumentSchema.safeParse({
  id: 'doc-csp',
  extension: { nested: 'ok' },
});
const eventOk = EventSchema.safeParse({ id: 'e-csp', priorityChange: Priority.PRIORITY_HIGH });
const notifBad = NotificationSchema.safeParse({ id: 'n-csp', email: 'a@b.com', sms: '555' });
const treeOk = TreeNodeSchema.safeParse({ value: 'root', children: [{ value: 'c', children: [] }] });
const treeBad = TreeNodeSchema.safeParse({
  value: 'root',
  children: [{ value: 'c', extraNested: true, children: [] }],
});
const prioBad = PrioritySchema.safeParse('BAD');
const ipv4Ok = z.ipv4().safeParse('192.168.1.1').success;
const ipv6Ok = z.ipv6().safeParse('2001:0db8:85a3::8a2e:0370:7334').success;
const ipBad =
  !z.ipv4().safeParse('999.999.999.999').success && !z.ipv6().safeParse('999.999.999.999').success;
const urlOk = z.url({ protocol: /^https?$/i }).safeParse('https://example.com').success;
const urlJsBad = !z.url({ protocol: /^https?$/i }).safeParse('javascript:alert(1)').success;
const anySchema = z.looseObject({ '@type': z.string() });
const anyParsed = anySchema.safeParse({ '@type': 'type.googleapis.com/test', extra: 42 });

const checks: Array<[string, boolean]> = [
  ['userOk', userOk.success],
  ['userBad', !userBad.success],
  ['catOk', catOk.success],
  ['catBad', !catBad.success],
  ['docOk', docOk.success && docOk.data.extension?.['nested'] === 'ok'],
  ['docMissingType', !docMissingType.success],
  ['eventOk', eventOk.success],
  ['notifBad', !notifBad.success],
  ['treeOk', treeOk.success],
  ['treeBad', !treeBad.success],
  ['prioBad', !prioBad.success],
  ['ipv4Ok', ipv4Ok],
  ['ipv6Ok', ipv6Ok],
  ['ipBad', ipBad],
  ['urlOk', urlOk],
  ['urlJsBad', urlJsBad],
  ['anyParsed', anyParsed.success && anyParsed.data.extra === 42],
];

const failures = checks.filter(([, ok]) => !ok).map(([name]) => name);
if (failures.length > 0) {
  console.error('jitless assertions failed:', failures.join(', '));
  process.exit(1);
}
