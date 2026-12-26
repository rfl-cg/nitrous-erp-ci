import type { Page } from "@playwright/test";
import { segurarPedidos } from "./requisicoes";

// ROB-141: rede lenta de mentira para os pedaços de tela. Uma rota por `lazyRouteComponent` muda o endereço na hora e só troca a tela
// quando o pedaço chega; segurando o pedido, o spec olha a tela velha nesse intervalo (ou prova que a tela nova não pede pedaço nenhum).

/**
 * Segura o JavaScript das telas com estes nomes de arquivo («Shell», «Configurar»); sem nome, todo pedaço pedido daqui em diante.
 * Sem `liberar()`, ficam presos até a página fechar.
 * Vale no Vite de desenvolvimento (`/src/.../Nome.tsx`) e no build (`/assets/Nome-hash.js`).
 */
export function segurarPedacos(page: Page, ...nomes: string[]) {
  const nome = nomes.length ? `(?:${nomes.join("|")})` : "[^/?]+?";
  return segurarPedidos(page, new RegExp(`/(?:assets/${nome}-[\\w-]+\\.js|src/(?:[^?]*/)?${nome}\\.tsx?)(?:\\?.*)?$`));
}
