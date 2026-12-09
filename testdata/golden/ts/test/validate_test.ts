import { z } from 'zod';
import { UserSchema, CategorySchema } from '../gen/user.type.js';
import { UserSchema as UserValidateSchema } from '../gen/user_validate.type.js';
import { UserSchema as UserBigIntSchema } from '../gen/user_bigint.type.js';
import { UserSchema as UserZodV4Schema, CategorySchema as CategoryZodV4Schema } from '../gen/user_zod_v4.type.js';
// Note: Requires zod ^3.23.0 for .base64() support

// Helper to count pass/fail
let passed = 0;
let failed = 0;
let total = 0;

function assert(name: string, fn: () => boolean) {
  total++;
  try {
    if (fn()) {
      passed++;
      console.log(`ok ${total} - ${name}`);
    } else {
      failed++;
      console.log(`not ok ${total} - ${name}`);
    }
  } catch (e) {
    failed++;
    console.log(`not ok ${total} - ${name}: ${e}`);
  }
}

// Test 1: Valid user parses successfully
assert('valid user parses', () => {
  const result = UserSchema.safeParse({
    id: 'user-1',
    displayName: 'Test User',
    email: 'test@example.com',
    status: 'Active',
  });
  if (!result.success) console.error(result.error);
  return result.success;
});

// Test 2: Default values are applied
assert('default values applied', () => {
  const result = UserSchema.safeParse({});
  if (!result.success) return false;
  return result.data.displayName === '' && result.data.roles !== undefined;
});

// Test 3: Invalid data is rejected
assert('invalid data rejected by validate schema', () => {
  const result = UserValidateSchema.safeParse({
    email: 'not-an-email',
  });
  return !result.success;
});

// Test 4: Map fields default to empty
assert('map fields default to empty object', () => {
  const result = UserSchema.safeParse({});
  if (!result.success) return false;
  return typeof result.data.metadata === 'object';
});

// Test 5: Array fields default to empty
assert('array fields default to empty array', () => {
  const result = UserSchema.safeParse({});
  if (!result.success) return false;
  return Array.isArray(result.data.roles);
});

// Test 6: Enum has default value
assert('enum has default value', () => {
  const result = UserSchema.safeParse({});
  if (!result.success) return false;
  // Status should have a default string value, not be undefined
  return result.data.status !== undefined;
});

// Test: Oneof mutual exclusion runtime test
assert('oneof mutual exclusion', () => {
  const result = UserSchema.safeParse({
    contactEmail: 'a@a.com',
    contactPhone: '1234567890',
  });
  return !result.success; // should fail
});

// Age boundary: -1 (fail), 0 (pass), 150 (pass), 151 (fail)
assert('age boundary', () => {
  const base = { email: 'test@example.com', displayName: 'Test', roles: ['user'] };
  const r1 = UserValidateSchema.safeParse({ ...base, age: -1 });
  const r2 = UserValidateSchema.safeParse({ ...base, age: 0 });
  const r3 = UserValidateSchema.safeParse({ ...base, age: 150 });
  const r4 = UserValidateSchema.safeParse({ ...base, age: 151 });
  if (r1.success) console.error('  FAIL: age=-1 should fail but passed');
  if (!r2.success) console.error('  FAIL: age=0 should pass but failed:', JSON.stringify(r2.error.issues.map(i => ({p: i.path, m: i.message}))));
  if (!r3.success) console.error('  FAIL: age=150 should pass but failed:', JSON.stringify(r3.error.issues.map(i => ({p: i.path, m: i.message}))));
  if (r4.success) console.error('  FAIL: age=151 should fail but passed');
  return !r1.success && r2.success && r3.success && !r4.success;
});

// Empty string for required fields (should fail if min_len=1)
assert('empty string for required field', () => {
  const result = UserValidateSchema.safeParse({
    displayName: '',
  });
  return !result.success;
});

// Prototype pollution: test a map field with own-enumerable __proto__ / constructor / prototype keys independently
assert('prototype pollution neutralizes __proto__', () => {
  const poisoned = Object.create(null);
  poisoned['__proto__'] = { hacked: true };
  const result = UserSchema.safeParse({
    metadata: poisoned
  });
  return !result.success || (
    !Object.prototype.hasOwnProperty.call(result.data.metadata, '__proto__') &&
    (result.data.metadata as Record<string, unknown>)['hacked'] === undefined
  );
});

assert('prototype pollution rejects constructor', () => {
  const poisoned = Object.create(null);
  poisoned['constructor'] = 'polluted';
  const result = UserSchema.safeParse({
    metadata: poisoned
  });
  return !result.success;
});

assert('prototype pollution rejects prototype', () => {
  const poisoned = Object.create(null);
  poisoned['prototype'] = 'polluted';
  const result = UserSchema.safeParse({
    metadata: poisoned
  });
  return !result.success;
});

// BigInt boundary: test with string "123", number 123, and unsafe integer "9007199254740993"
assert('bigint boundary', () => {
  const r1 = UserBigIntSchema.safeParse({ bigNumber: "123" });
  const r2 = UserBigIntSchema.safeParse({ bigNumber: 123 });
  const r3 = UserBigIntSchema.safeParse({ bigNumber: "9007199254740993" });
  return r1.success && r2.success && r3.success;
});

// Recursive type: parse a nested Category with children
assert('recursive type parse', () => {
  const result = CategorySchema.safeParse({
    name: 'root',
    children: [
      { name: 'child', children: [] }
    ]
  });
  return result.success;
});

// Zod v4 strict schema: valid parse, validation constraints, strictness, oneof, ISO timestamp, and recursive Category
assert('zod v4 valid user parses', () => {
  const result = UserZodV4Schema.safeParse({
    id: 'user-1',
    displayName: 'Test User',
    email: 'test@example.com',
    roles: ['admin'],
    status: 'USER_STATUS_ACTIVE',
    createdAt: '2026-12-09T10:00:00Z',
  });
  if (!result.success) console.error(result.error);
  return result.success;
});

assert('zod v4 rejects invalid email, age, and empty roles', () => {
  const badEmail = UserZodV4Schema.safeParse({ displayName: 'Test', email: 'not-an-email', roles: ['user'] });
  const badAge = UserZodV4Schema.safeParse({ displayName: 'Test', email: 'test@example.com', roles: ['user'], age: 151 });
  const badRoles = UserZodV4Schema.safeParse({ displayName: 'Test', email: 'test@example.com', roles: [] });
  return !badEmail.success && !badAge.success && !badRoles.success;
});

assert('zod v4 strictObject rejects unknown fields', () => {
  const result = UserZodV4Schema.safeParse({
    displayName: 'Test',
    email: 'test@example.com',
    roles: ['user'],
    unknownKey: 1,
  });
  return !result.success;
});

assert('zod v4 oneof mutual exclusion emits custom issue code', () => {
  const result = UserZodV4Schema.safeParse({
    displayName: 'Test',
    email: 'test@example.com',
    roles: ['user'],
    contactEmail: 'a@a.com',
    contactPhone: '1234567890',
  });
  return !result.success && result.error.issues.some((i) => i.code === 'custom');
});

assert('zod v4 recursive Category parse and strict rejection', () => {
  const ok = CategoryZodV4Schema.safeParse({
    name: 'root',
    children: [{ name: 'child', children: [] }],
  });
  const bad = CategoryZodV4Schema.safeParse({
    name: 'root',
    extraField: true,
    children: [],
  });
  return ok.success && !bad.success;
});

// Strict CSP mode (z.config({ jitless: true }))
assert('zod v4 jitless mode validates generated schemas and v4 primitives', () => {
  z.config({ jitless: true });

  const userOk = UserZodV4Schema.safeParse({
    displayName: 'CSP User',
    email: 'csp@example.com',
    roles: ['viewer'],
    createdAt: '2026-12-09T10:00:00+02:00',
  });
  const catOk = CategoryZodV4Schema.safeParse({
    name: 'root',
    children: [{ name: 'leaf', children: [] }],
  });
  const ipv4Ok = z.ipv4().safeParse('192.168.1.1').success;
  const ipv6Ok = z.ipv6().safeParse('2001:0db8:85a3::8a2e:0370:7334').success;
  const ipBad = !z.ipv4().safeParse('999.999.999.999').success && !z.ipv6().safeParse('999.999.999.999').success;
  const urlOk = z.url({ protocol: /^https?$/i }).safeParse('https://example.com').success;
  const urlJsBad = !z.url({ protocol: /^https?$/i }).safeParse('javascript:alert(1)').success;
  const anySchema = z.looseObject({ '@type': z.string() });
  const anyParsed = anySchema.safeParse({ '@type': 'type.googleapis.com/test', extra: 42 });

  return (
    userOk.success &&
    catOk.success &&
    ipv4Ok &&
    ipv6Ok &&
    ipBad &&
    urlOk &&
    urlJsBad &&
    anyParsed.success &&
    anyParsed.data.extra === 42
  );
});

console.log(`\n1..${total}`);
console.log(`# ${passed} passed, ${failed} failed`);
process.exit(failed > 0 ? 1 : 0);
