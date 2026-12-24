// Sessão do portal do contador (CT-02). É uma conta GLOBAL, separada dos usuários da empresa: o token da conta (nct_, 8 h) abre a
// carteira; o token de UMA empresa (15 min) abre os dados dela e é renovado com o da conta. Ficam no sessionStorage da aba (o
// contador pode ter várias empresas abertas em abas diferentes) e nunca se misturam com a sessão de usuário (`session.ts`).
import { createApi } from "@nitrous/api-client";
import { apagar, gravar as gravarTexto, ler as lerTexto } from "./armazenamento.ts";
import { ehStatus } from "./erro.ts";

const CHAVE_CONTA = "nitrous.contador.conta";
const chaveEmpresa = (tenant: string) => `nitrous.contador.empresa.${tenant}`;

const ler = (k: string) => lerTexto("sessao", k);
// sem armazenamento a sessão vale só até recarregar
const gravar = (k: string, v: string | null) => (v ? gravarTexto("sessao", k, v) : apagar("sessao", k));

let conta: string | null = ler(CHAVE_CONTA);
let tenantAtual: string | null = null;
let empresa: string | null = null;

export const temConta = () => !!conta;
export function entrarConta(token: string) {
  conta = token;
  gravar(CHAVE_CONTA, token);
}
export function sairConta() {
  conta = null;
  empresa = null;
  gravar(CHAVE_CONTA, null);
  if (tenantAtual) gravar(chaveEmpresa(tenantAtual), null);
}

/** Cliente da conta do contador (carteira, abrir empresa). Sem renovação: 8 h de sessão. */
export const apiConta = createApi({ getToken: () => conta, refresh: async () => null });

/** Cliente da empresa aberta: ao vencer (401), troca o token da conta por outro da mesma empresa. */
export const apiEmpresa = createApi({
  getToken: () => empresa,
  refresh: async () => (tenantAtual ? renovarEmpresa(tenantAtual) : null),
});

/**
 * Renova o token da empresa com o da conta. Devolve null só quando a conta já não vale ou o vínculo acabou (401, 403 ou 404): aí a
 * resposta 401 original é a certa e a tela leva à entrada. Rede caída ou 5xx na renovação lançam o erro: a chamada falha com ele, a
 * tela mostra «Tentar de novo» e a sessão de 8 h NÃO é encerrada por uma oscilação (QUAL-39).
 */
async function renovarEmpresa(tenant: string): Promise<string | null> {
  try {
    return await abrirEmpresa(tenant);
  } catch (e) {
    if (ehStatus(e, 401)) return null;
    throw e;
  }
}

/**
 * Abre a empresa: o servidor confere o vínculo e devolve o token curto dela. Devolve null só quando o acesso acabou (403 ou 404:
 * a empresa saiu da carteira ou revogou o vínculo). Falha de rede ou 5xx lança o erro, para a tela mostrar «Tentar de novo» em vez
 * de dizer que a empresa saiu da carteira (UX-44).
 */
export async function abrirEmpresa(tenant: string): Promise<string | null> {
  try {
    const r = await apiConta.call(apiConta.client.POST("/contador/empresas/{tenant_id}/sessao", { params: { path: { tenant_id: tenant } } }));
    tenantAtual = tenant;
    empresa = r.access_token;
    gravar(chaveEmpresa(tenant), r.access_token);
    return r.access_token;
  } catch (e) {
    if (ehStatus(e, 403, 404)) return null;
    throw e;
  }
}
