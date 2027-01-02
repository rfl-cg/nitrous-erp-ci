import { limparCNPJ } from "./format";
import { api } from "./session";
import { caberNoCadastro, dadosDaReceita, type DadosEmpresa, type EmpresaReceita } from "./consulta-cnpj-mapa";
import { BLOCO_ENDERECO, cnpjCompleto, documentoSaiu, mesmoTexto, preencher, type EstadoConsulta } from "./auto-consulta";
import { useAutoConsulta } from "./useAutoConsulta";

export * from "./consulta-cnpj-mapa";

/**
 * Consulta de CNPJ (Receita): o único lugar do web que chama `/consultas/cnpj` e normaliza a resposta (TD-02). A de CEP fica em `consulta-cep.ts` (TD-02b).
 * «Configurar o Nitrous» (ONB-01), dados da empresa, cadastro de pessoa e dados fiscais da loja
 * usam `useCnpjAuto` (ou `buscarEmpresaReceita`) e só escolhem quais campos preencher. O mapeamento puro fica em `consulta-cnpj-mapa.ts`.
 */

/** Chama a consulta com o CNPJ (só os caracteres válidos) e devolve a resposta crua. Lança `ApiError` se falhar. */
export async function buscarEmpresaReceita(cnpj: string): Promise<EmpresaReceita> {
  return api.call(api.client.GET("/consultas/cnpj/{cnpj}", { params: { path: { cnpj: limparCNPJ(cnpj) } } }));
}

/** O CNPJ que se consulta sozinho quando fica completo (CNPJ-62): `digitou` no onChange, `estado` para o `CnpjStatus`. */
export function useCnpjAuto(o: { aoAchar?: (r: EmpresaReceita, cnpj: string, campo: string) => void; aoFalhar?: (erro: unknown, cnpj: string, campo: string) => void; aoSair?: (campo: string, de: string) => void; conhecido?: string } = {}) {
  return useAutoConsulta<EmpresaReceita>({ ...o, completo: cnpjCompleto, saiu: documentoSaiu, buscar: buscarEmpresaReceita });
}

/** Grava `campos` por cima dos dados atuais da loja (os dados fiscais que «Dados fiscais da loja» também usa) e devolve o que ficou. */
export async function gravarDadosLoja(loja: string, campos: Partial<DadosEmpresa>): Promise<DadosEmpresa> {
  const atual = await api.call(api.client.GET("/lojas/{id}/empresa", { params: { path: { id: loja } } }));
  return api.call(api.client.PUT("/lojas/{id}/empresa", { params: { path: { id: loja } }, body: { ...atual, ...campos } }));
}

/** O cadastro gravado tem um endereço e a Receita diz outro: salvar não troca (só completa o vazio), e o aviso diz como trocar. */
export function avisoEnderecoMantido(salvo: string | undefined, estado: EstadoConsulta<EmpresaReceita>) {
  return estado.fase === "achou" && salvo && !mesmoTexto(salvo, dadosDaReceita(estado.dados).logradouro) ? "Para alterar, use Dados da empresa." : "";
}

/** Numa loja que já existe, grava o que a Receita trouxe só nos campos do cadastro que estão vazios. */
export async function completarDadosLoja(loja: string, cnpj: string, dados: Partial<DadosEmpresa>) {
  const atual = await api.call(api.client.GET("/lojas/{id}/empresa", { params: { path: { id: loja } } }));
  const { mudancas } = preencher(atual, { ...caberNoCadastro(dados), cnpj: limparCNPJ(cnpj) }, {}, [BLOCO_ENDERECO]);
  if (Object.keys(mudancas).length) await api.call(api.client.PUT("/lojas/{id}/empresa", { params: { path: { id: loja } }, body: { ...atual, ...mudancas } }));
}

/** Cria a loja e, com os dados que a tela mostrou, grava o cadastro dela (sem consultar de novo). `completa: false` se só o cadastro falhou. */
export async function criarLoja(nome: string, cnpj: string, dados?: Partial<DadosEmpresa>) {
  const num = limparCNPJ(cnpj);
  const loja = await api.call(api.client.POST("/lojas", { body: { nome: nome.trim(), ...(num ? { cnpj: num } : {}) } }));
  if (!dados) return { loja, completa: true };
  try {
    await gravarDadosLoja(loja.id, { ...caberNoCadastro(dados), ...(num ? { cnpj: num } : {}) });
    return { loja, completa: true };
  } catch {
    return { loja, completa: false };
  }
}
