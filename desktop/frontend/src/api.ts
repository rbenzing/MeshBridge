// Compatibility re-exports for the pre-redesign views. The helpers live in bridge/ and config/
// (docs/ux/07-implementation-plan.md §2, step S1); new code imports from there. Removed with those views (§11).
export * from './bridge/types';
export * from './bridge/native';
export * from './bridge/api';
export * from './bridge/errors';
export * from './bridge/delivery';
export * from './bridge/identity';
export * from './config/validate';
export * from './config/impact';
