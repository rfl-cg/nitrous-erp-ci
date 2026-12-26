// TEST-39: o spec só lê as rotas registradas, casa caminhos e navega dentro do navegador (`import("/src/router.tsx")`).
// (`matchRoutes` devolve o resultado cru; o spec faz o `as` para o que lê.)
// O tipo real puxaria o app inteiro para o tsc do E2E (~2 min); o tsconfig mapeia `/src/router.tsx` para este arquivo.
export const router: {
  routesById: Record<string, { id: string; fullPath: string; path?: string }>;
  matchRoutes(caminho: string, busca: object): unknown;
  navigate(opcoes: { to: string }): Promise<void>;
};
