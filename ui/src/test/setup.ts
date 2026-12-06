import "@testing-library/jest-dom/vitest";

// jsdom has no ResizeObserver; the graph view only needs it to exist.
class NoopResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= NoopResizeObserver as unknown as typeof ResizeObserver;
