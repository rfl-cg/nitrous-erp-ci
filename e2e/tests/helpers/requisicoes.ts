import { expect, type Page, type Request } from "@playwright/test";

/**
 * Anota as requisições `metodo caminho` da página a partir de agora (QUAL-08b): a lista devolvida vai enchendo com a query
 * de cada chamada. Serve para provar quantas idas ao servidor uma tela faz ao abrir (dependência de gancho errada vira laço
 * de requisições ou tela que não atualiza). `caminho` é o pathname exato, ex.: "/v1/painel/dados".
 */
export function contarRequisicoes(page: Page, metodo: string, caminho: string): string[] {
  const vistas: string[] = [];
  page.on("request", (r) => {
    const u = new URL(r.url());
    if (r.method() === metodo && u.pathname === caminho) vistas.push(u.search);
  });
  return vistas;
}

/**
 * Janela de silêncio (TEST-35, no lugar do `networkidle`): passam `ms` sem nenhuma requisição `metodo` a um dos `caminhos` (pathname
 * exato). Uma chamada repetida que chegue tarde reprova aqui, em vez de passar despercebida depois da contagem. Use depois de a tela
 * mostrar o conteúdo e de `assentar`, antes de conferir o tamanho da lista de `contarRequisicoes`.
 */
export async function semNovaRequisicao(page: Page, metodo: string, caminhos: string[], ms = 500) {
  const vindo = page.waitForRequest((r) => r.method() === metodo && caminhos.includes(new URL(r.url()).pathname), { timeout: ms });
  await expect(vindo, `nova requisição ${metodo} ${caminhos.join(", ")} depois de a tela assentar`).rejects.toThrow(/Timeout/);
}

/**
 * Segura no meio do caminho os pedidos que casam com `alvo` (só os de `metodo`, quando dado), feitos depois desta chamada, até
 * `liberar()`. `chegaram()` diz quantos já passaram pela rota. `liberar()` solta os presos e os seguintes. Se o que ficar preso for a
 * própria página (navegação de documento), o `expect` e o `evaluate` do Playwright só respondem depois de solta: olhe a tela velha de
 * dentro dela (veja `mobile-rota-preguicosa.spec.ts`). `so` estreita pelo conteúdo do pedido (o resto segue).
 */
export async function segurarPedidos(page: Page, alvo: RegExp | ((url: URL) => boolean), metodo?: string, so?: (r: Request) => boolean) {
  let chegadas = 0;
  let solta!: () => void;
  const portao = new Promise<void>((ok) => (solta = ok));
  await page.route(alvo, async (route) => {
    if (metodo && route.request().method() !== metodo) return route.fallback();
    if (so && !so(route.request())) return route.fallback();
    chegadas++;
    await portao;
    await route.continue();
  });
  return { chegaram: () => chegadas, liberar: solta };
}

/**
 * TEST-85: segura os `POST` de `caminho` (pathname exato), para abrir a janela em que um segundo clique dispararia outro pedido. O pedido
 * só segue para a API quando o teste chama `liberar()` (sem espera fixa: a janela dura o que o teste precisar). Chame-a em todo caminho
 * do teste (o `finally` do spec), senão o pedido preso derruba o `fechar` da página.
 */
export function segurarRequisicao(page: Page, caminho: string) {
  return segurarPedidos(page, (url) => url.pathname === caminho, "POST");
}
