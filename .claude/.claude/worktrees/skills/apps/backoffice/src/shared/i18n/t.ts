export type NestedKeyOf<T> = T extends Record<string, unknown>
  ? {
      [K in keyof T & string]: T[K] extends Record<string, unknown>
        ? `${K}.${NestedKeyOf<T[K]>}`
        : K;
    }[keyof T & string]
  : never;

export function lookup(dict: unknown, key: string): string {
  let current: unknown = dict;
  for (const part of key.split(".")) {
    if (typeof current !== "object" || current === null) {
      throw new Error(`clé i18n absente : ${key}`);
    }
    const record = current as Record<string, unknown>;
    if (!(part in record)) {
      throw new Error(`clé i18n absente : ${key}`);
    }
    current = record[part];
  }
  if (typeof current !== "string") {
    throw new Error(`clé i18n non-string : ${key}`);
  }
  return current;
}

export function t<D extends Record<string, unknown>>(
  dict: D,
  key: NestedKeyOf<D>,
): string {
  return lookup(dict, key);
}
