// Catálogo do campo sem sinal (LX-00a): responde à mesma consulta `GET /campo/catalogo`, mas a partir do que o sincronismo guardou
// no IndexedDB. Online a tela pergunta ao servidor (preço e saldo frescos); só quando a rede falha ela cai aqui.
// Fica de fora (e a tela avisa «precisa de internet» onde importa): «como vendedor» (precisa saber os grupos liberados, que não vêm no delta).
import type { Schemas } from "@nitrous/api-client";
import { api } from "../../lib/session";
import type { Escopo } from "../../lib/offline/armazem";
import { itensEmMemoria, metaCatalogo } from "../../lib/offline/catalogo";
import { ehErroDeRede, falhouUmRecurso, marcarOk } from "../../lib/offline/rede";
import { baseDoMeta, filtrarCatalogo, type ConsultaCampo } from "./catalogo-filtro";

// TEST-91: o filtro puro mora em `catalogo-filtro.ts` (carrega no Node); daqui saem as mesmas exportações de sempre.
export { filtrarCatalogo, type ConsultaCampo } from "./catalogo-filtro";

/** A foto que representa cada grupo na coluna do celular (CEL-05): a do primeiro produto com foto, do catálogo do aparelho. */
export async function fotosDosGrupos(e: Escopo): Promise<Record<string, string>> {
  const fotos: Record<string, string> = {};
  if (!(await metaCatalogo(e).ler())) return fotos;
  for (const i of await itensEmMemoria(e)) if (i.foto_id) fotos[i.grupo_id || "sem"] ??= i.foto_id;
  return fotos;
}

/** Consulta o catálogo: servidor primeiro; se a rede falhar, o catálogo do aparelho (se houver um). Outros erros da API sobem como sempre. */
export async function consultarCatalogo(e: Escopo, c: ConsultaCampo): Promise<Schemas["CatalogoCampo"]> {
  try {
    const r = await api.call(api.client.GET("/campo/catalogo", { params: { query: c } }));
    marcarOk();
    return r;
  } catch (x) {
    if (!ehErroDeRede(x)) throw x;
    void falhouUmRecurso();
    const m = await metaCatalogo(e).ler();
    if (!m) throw x;
    return filtrarCatalogo(await itensEmMemoria(e), c, baseDoMeta(e, m));
  }
}

/**
 * A mesma consulta, só no catálogo do aparelho (VC-12): a tela mostra isto no mesmo instante enquanto o servidor responde
 * (preço e saldo frescos chegam em seguida). `null` se o aparelho ainda não baixou o catálogo.
 */
export async function consultarCatalogoLocal(e: Escopo, c: ConsultaCampo): Promise<Schemas["CatalogoCampo"] | null> {
  const m = await metaCatalogo(e).ler();
  if (!m) return null;
  return filtrarCatalogo(await itensEmMemoria(e), c, baseDoMeta(e, m));
}
