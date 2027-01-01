import { defineConfig } from 'vitest/config'

// 以下文件会临时改写 globalThis / vi.stubGlobal / vi.resetModules，保持单文件隔离。
const ISOLATED_NODE_TESTS = [
  'src/components/AppTopBar.test.ts',
  'src/lib/artifactThumb.test.ts',
  'src/lib/onboarding.test.ts',
  'src/lib/sound.test.ts',
  'src/lib/workbench.test.ts',
]

const THREAD_POOL_OPTIONS = {
  threads: {
    maxThreads: 4,
  },
} as const

export default defineConfig({
  test: {
    pool: 'threads',
    poolOptions: THREAD_POOL_OPTIONS,
    projects: [
      {
        test: {
          name: 'unit-pure',
          environment: 'node',
          pool: 'threads',
          poolOptions: THREAD_POOL_OPTIONS,
          isolate: false,
          include: ['src/**/*.test.ts'],
          exclude: ['e2e/**', 'node_modules/**', 'dist/**', ...ISOLATED_NODE_TESTS],
        },
      },
      {
        test: {
          name: 'unit-isolated',
          environment: 'node',
          pool: 'threads',
          poolOptions: THREAD_POOL_OPTIONS,
          isolate: true,
          include: [...ISOLATED_NODE_TESTS, 'src/**/*.test.tsx'],
          exclude: ['e2e/**', 'node_modules/**', 'dist/**'],
        },
      },
    ],
  },
})
