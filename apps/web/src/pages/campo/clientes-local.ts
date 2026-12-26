// Escolha de cliente do campo com e sem sinal (VC-08): online pergunta ao servidor (`GET /clientes`, como o VC-05); se a rede falhar,
// responde do cache do aparelho (`lib/offline/clientes`). Os cadastros feitos sem sinal que ainda não subiram entram nos dois casos,
// marcados como novos. Só a carteira do vendedor (ou todos, se ele não tem carteira) está no aparelho.
import { api } from "../../lib/session";
import type { Escopo } from "../../lib/offline/armazem";
import { clientesLocais, type ClienteLocal } from "../../lib/offline/clientes";
import { ehErroDeRede, falhouUmRecurso, marcarOk } from "../../lib/offline/rede";
import { digits } from "../../lib/format";
import { telefoneDe } from "../../lib/pessoa";
import { palavrasDe } from "./busca";
import { casaCliente, casaPalavras, textoDoCliente } from "./cliente-busca";
import { deResumo, POR_PAGINA, type ClienteCampo } from "./cliente";
import { clientesProvisorios } from "./fila-campo";

// TEST-91: a busca pura mora em `cliente-busca.ts` (carrega no Node); daqui sai a mesma exportação de sempre.
export { casaCliente } from "./cliente-busca";

export type ConsultaClientesCampo = { termo: string; vendedor_id?: string; page: number; per_page?: number };
export type PaginaClientes = { items: ClienteCampo[]; total: number };

const ordem = (a: ClienteCampo, b: ClienteCampo) => a.nome.localeCompare(b.nome, "pt-BR", { sensitivity: "base" });

const deLocal = (c: ClienteLocal): ClienteCampo => ({
  id: c.id,
  nome: c.nome,
  razaoSocial: c.razao_social || undefined,
  documento: c.documento || undefined,
  documentoFormatado: c.documento_formatado || undefined,
  cidade: c.cidade || undefined,
  uf: c.uf || undefined,
  telefone: telefoneDe(c) || undefined,
});

// O texto de busca de cada cliente do cache, calculado uma vez (a lista vem nova do IndexedDB a cada tecla; a chave é o id e a versão `atualizado_em`).
const textos = new Map<string, { em: string; texto: string }>();
const textoLocal = (x: ClienteLocal) => {
  const t = textos.get(x.id);
  if (t && t.em === x.atualizado_em) return t.texto;
  const texto = textoDoCliente({ ...deLocal(x), fones: `${digits(x.telefone)} ${digits(x.celular)}`, codigo: x.codigo });
  textos.set(x.id, { em: x.atualizado_em, texto });
  return texto;
};

async function doAparelho(e: Escopo, c: ConsultaClientesCampo, provisorios: ClienteCampo[]): Promise<PaginaClientes> {
  const todos = (await clientesLocais(e).listar()).filter((x) => !c.vendedor_id || x.vendedor_id === c.vendedor_id);
  const palavras = palavrasDe(c.termo);
  const achados = todos.filter((x) => !palavras.length || casaPalavras(textoLocal(x), palavras)).map(deLocal).sort(ordem);
  const novos = provisorios.filter((p) => casaCliente(p, c.termo)).sort(ordem);
  const lista = [...novos, ...achados];
  const per = c.per_page ?? POR_PAGINA;
  return { items: lista.slice((c.page - 1) * per, c.page * per), total: lista.length };
}

/**
 * Uma página de clientes. `vendedor_id` = só a carteira. O servidor é a fonte; sem rede, o aparelho responde (uma lista vazia se ele nunca
 * sincronizou: a tela diz que é preciso sinal para buscar).
 */
export async function consultarClientes(e: Escopo, c: ConsultaClientesCampo): Promise<PaginaClientes> {
  const provisorios = await clientesProvisorios(e);
  const per = c.per_page ?? POR_PAGINA;
  try {
    const r = await api.call(api.client.GET("/clientes", { params: { query: { ativo: "true", ...(c.termo ? { q: c.termo } : {}), ...(c.vendedor_id ? { vendedor_id: c.vendedor_id } : {}), page: c.page, per_page: per } } }));
    marcarOk();
    const novos = c.page === 1 ? provisorios.filter((p) => casaCliente(p, c.termo)).sort(ordem) : [];
    return { items: [...novos, ...r.items.map(deResumo)], total: r.total + (c.page === 1 ? novos.length : 0) };
  } catch (x) {
    if (!ehErroDeRede(x)) throw x;
    void falhouUmRecurso();
    return doAparelho(e, c, provisorios);
  }
}
