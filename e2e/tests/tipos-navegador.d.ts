// TEST-39: tipos globais do código do app arrastado pelos imports `/src/*` dos specs (mapa em `tsconfig.json`).
// O E2E não instala o `vite/client`; o `router` tem tipo próprio em `tipos-navegador/router.d.ts`.
// Se o app passar a usar outro recurso do vite (`import.meta.glob`, `declare const __X__`, `*.svg`) num arquivo que um spec importa, o tipo entra aqui.
interface ImportMeta {
  readonly env: Record<string, string | boolean | undefined>;
}
declare module "*?url" {
  const url: string;
  export default url;
}
