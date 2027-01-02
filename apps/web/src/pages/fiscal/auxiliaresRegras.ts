// Regras e estado compartilhados de Cadastros e Configurações Fiscais (/fiscal/auxiliares) entre desktop e celular (CEL-15B, regra 8).
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { normalizarReceita, useCnpjAuto } from "../../lib/consulta-cnpj";
import { msgCampos, msgErroCampo, msgErroSimples } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { contagem, limparCNPJ, maskCNPJ, validarCNPJ } from "../../lib/format";
import { api, useCan, useLojaDoFormulario, useMe } from "../../lib/session";
import { modoUIAgora } from "../../shell/modo-ui";
import { useEscritor } from "../../lib/useEscritor";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { acaoConflitoDeEdicao, acaoDoConflito } from "../../lib/versao-edicao";
import { useConfirm, useToast } from "../../ui/ui";
import { enviarCertificadoA1 } from "./config-corpo";
import { useConfigFiscal, useGruposTrib, type Grupo, type Intermediador, type Natureza, type Regra } from "./comum";
import { useRecursosNFe } from "./recursos";

export type AbaAux = "naturezas" | "tributacoes" | "regras-ncm" | "intermediadores" | "transacoes" | "configuracoes" | "certificado";

export const ABAS_AUX: { value: AbaAux; label: string }[] = [
  { value: "naturezas", label: "Naturezas de operações" },
  { value: "tributacoes", label: "Tributações" },
  { value: "regras-ncm", label: "Regras por NCM" },
  { value: "intermediadores", label: "Intermediadores" },
  { value: "transacoes", label: "Transações de pagamento" },
  { value: "configuracoes", label: "Configurações" },
  { value: "certificado", label: "Certificado digital" },
];

const ABAS_VALIDAS = new Set<string>(ABAS_AUX.map((a) => a.value));

export function useAbaFiscalAux() {
  const nav = useNavigate();
  const { etapas, aba: abaPedida } = useSearch({ strict: false }) as { etapas?: unknown; aba?: unknown };
  const emEtapas = String(etapas ?? "") === "1";
  const inicial = (): AbaAux => {
    if (emEtapas) return "configuracoes";
    const pedida = String(abaPedida ?? "");
    return ABAS_VALIDAS.has(pedida) ? (pedida as AbaAux) : "naturezas";
  };
  const [aba, setAba] = useEstadoDaTela<AbaAux>("fiscal-aux:aba", inicial);
  // Só aplica o parâmetro do endereço quando o endereço muda (evita sobrescrever a aba tocada ao girar a tela).
  useReiniciarNaTela("fiscal-aux:url", `${emEtapas ? "1" : "0"}|${String(abaPedida ?? "")}`, () => {
    if (emEtapas) setAba("configuracoes");
    else {
      const pedida = String(abaPedida ?? "");
      if (ABAS_VALIDAS.has(pedida)) setAba(pedida as AbaAux);
    }
  });
  const irEtapas = (ligar: boolean) => nav({ to: "/fiscal/auxiliares" as never, search: (ligar ? { etapas: 1 } : {}) as never, replace: true });
  return { aba, setAba, emEtapas, irEtapas };
}

// ---------- Naturezas de operação ----------

export type NatInput = Schemas["NaturezaOperacaoInput"];
export type PadraoLoja = Schemas["NaturezaPadraoLoja"]["padrao"];
export type NatEdit = { id?: string; v: NatInput; somenteLeitura?: boolean };

export const natVazia = (lojas: string[]): NatInput => ({
  nome: "", padrao: "", tipo: "saida", finalidade: 1, consumidor_final: false, atendimento: 0,
  grupo_id: "", cfop_interno: "", cfop_interestadual: "", info_complementar: "", lojas,
});

/** Antes de salvar o nome novo: quantas regras fiscais (que citam a natureza pelo nome) vão junto. Só a caixa não muda nada. */
export function avisoRegras(natureza: Natureza | undefined, nome: string): string | undefined {
  const chave = (t: string) => t.trim().toLowerCase();
  if (!natureza?.em_regras || !nome.trim() || chave(nome) === chave(natureza.nome)) return undefined;
  const partes = [
    natureza.em_itens > 0 && contagem(natureza.em_itens, "produto", "produtos"),
    natureza.em_grupos_produtos > 0 && contagem(natureza.em_grupos_produtos, "grupo de produtos", "grupos de produtos"),
    natureza.em_regras_ncm > 0 && contagem(natureza.em_regras_ncm, "regra por NCM", "regras por NCM"),
  ].filter(Boolean);
  const onde = partes.length > 1 ? `${partes.slice(0, -1).join(", ")} e ${partes.at(-1)}` : partes.join("");
  return natureza.nome_repetido
    ? `Há outra natureza com o mesmo nome: ${contagem(natureza.em_regras, "a regra fiscal continua vinculada", "as regras fiscais continuam vinculadas")} a ela (${onde}).`
    : `${contagem(natureza.em_regras, "regra fiscal passará a usar", "regras fiscais passarão a usar")} o novo nome (${onde}).`;
}

export function useNaturezasAux(celular = false) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const { confirm, node } = useConfirm();
  const [q, setQ] = useEstadoDaTela("fiscal-aux-nat:q", "");
  const [edit, setEdit] = useEstadoDaTela<NatEdit | null>("fiscal-aux-nat:edit", null);
  const [snap, setSnap] = useEstadoDaTela<string>("fiscal-aux-nat:snap", "");
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("fiscal-aux-nat:erros", {});
  // erro-silencioso: quem usa o hook trata a falha com CorpoDaLista/ListaCelular
  const lista = useQuery({
    queryKey: ["fiscal-naturezas-aux", q],
    queryFn: () => api.call(api.client.GET("/fiscal/naturezas", { params: { query: { q: q || undefined, per_page: 200 } } })),
  });
  // erro-silencioso: quem usa o hook exibe ErroApoio
  const grupos = useGruposTrib({ enabled: !!edit });
  const lojas = me.data?.lojas ?? [];
  const invalidar = () => (
    qc.invalidateQueries({ queryKey: ["fiscal-naturezas-aux"] }),
    qc.invalidateQueries({ queryKey: ["fiscal-naturezas"] }),
    qc.invalidateQueries({ queryKey: ["fiscal-grupos"] })
  );
  const aberto = useRef<NatEdit | null>(null);
  const abrir = (n?: Natureza, somenteLeitura = false) => {
    setErros({});
    const inicial: NatEdit = n
      ? {
          id: n.id, somenteLeitura,
          v: {
            versao: n.atualizado_em, nome: n.nome, padrao: n.padrao ?? "", tipo: n.tipo, finalidade: n.finalidade,
            consumidor_final: n.consumidor_final, atendimento: n.atendimento, grupo_id: n.grupo_id,
            cfop_interno: n.cfop_interno, cfop_interestadual: n.cfop_interestadual,
            info_complementar: n.info_complementar ?? "", lojas: n.lojas, padroes_por_loja: n.padroes_por_loja ?? [],
          },
        }
      : { v: natVazia(lojas.map((l) => l.id)) };
    aberto.current = inicial;
    setSnap(JSON.stringify(inicial.v));
    setEdit(inicial);
  };
  const fechar = () => {
    setEdit(null);
    setErros({});
    setSnap("");
  };
  useEffect(() => {
    if (!edit?.id || edit !== aberto.current) return;
    const atual = lista.data?.items.find((x) => x.id === edit.id);
    if (atual && atual.atualizado_em !== edit.v.versao) abrir(atual, edit.somenteLeitura);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reabre só quando a lista chega com versão nova
  }, [lista.data]);

  const { executar: salvar, ocupado } = useAcaoUnicaDaTela("fiscal-aux-nat:salvar", async () => {
    if (!edit) return;
    try {
      if (edit.id) await api.call(api.client.PUT("/fiscal/naturezas/{id}", { params: { path: { id: edit.id } }, body: edit.v }));
      else await api.call(api.client.POST("/fiscal/naturezas", { body: edit.v }));
      toast(edit.id ? "Natureza atualizada" : "Natureza criada");
      fechar();
      invalidar();
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));
      } else toast("Não foi possível salvar.", "erro");
    }
  });

  const { executar: executarExclusao, ocupado: excluindo } = useAcaoUnicaDaTela("fiscal-aux-nat:excluir", async (n: Natureza) => {
    try {
      await api.call(api.client.DELETE("/fiscal/naturezas/{id}", { params: { path: { id: n.id } } }));
      toast("Natureza excluída");
      invalidar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  });

  const excluir = async (n: Natureza) => {
    if (!(await confirm("Excluir a natureza?", `«${n.nome}» será removida da lista. Naturezas usadas em notas ou em regras fiscais não podem ser excluídas.`, "Excluir", true, "Cancelar", celular))) return;
    await executarExclusao(n);
  };

  const set = (p: Partial<NatInput>) => edit && setEdit({ ...edit, v: { ...edit.v, ...p } });
  const sujo = !!edit && !edit.somenteLeitura && JSON.stringify(edit.v) !== snap;
  const gravada = lista.data?.items.find((n) => n.id === edit?.id);
  const aviso = edit?.v ? avisoRegras(gravada, edit.v.nome) : undefined;

  return { can, q, setQ, edit, erros, lista, grupos, lojas, abrir, fechar, salvar, ocupado, excluir, excluindo, set, sujo, aviso, node };
}

// ---------- Grupos de tributação ----------

export const regraVazia = (ufs: string[] = []): Regra => ({
  ufs,
  icms: { situacao: "102", origem: 0 },
  ipi: { situacao: "" },
  pis: { situacao: "49" },
  cofins: { situacao: "49" },
  ibscbs: { situacao: "000", classificacao: "000001", cbs: {}, ibs_estadual: {}, ibs_municipal: {} },
});

export type AbaTrib = "icms" | "ipi" | "pis" | "cofins" | "ibscbs" | "estados";
export type TribEdit = { id?: string; versao?: string; nome: string; regras: Regra[]; somenteLeitura?: boolean };

export const COM_ICMS_PROPRIO = ["00", "10", "20", "51", "70", "90", "900"];
export const COM_REDUCAO = ["20", "51", "70", "90", "900"];
export const COM_ST = ["10", "30", "70", "90", "201", "202", "203", "900", "60", "500"];
export const COM_CREDITO = ["101", "201", "900"];

export function useTributacoesAux(celular = false) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  // erro-silencioso: quem usa o hook exibe ErroOpcoes
  const config = useConfigFiscal();
  const { confirm, node } = useConfirm();
  const [q, setQ] = useEstadoDaTela("fiscal-aux-trib:q", "");
  const [edit, setEdit] = useEstadoDaTela<TribEdit | null>("fiscal-aux-trib:edit", null);
  const [snap, setSnap] = useEstadoDaTela<string>("fiscal-aux-trib:snap", "");
  const [sel, setSel] = useEstadoDaTela("fiscal-aux-trib:sel", 0);
  const [aba, setAba] = useEstadoDaTela<AbaTrib>("fiscal-aux-trib:aba", "icms");
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("fiscal-aux-trib:erros", {});
  // erro-silencioso: quem usa o hook trata a falha com CorpoDaLista/ListaCelular
  const lista = useQuery({
    queryKey: ["fiscal-grupos-aux", q],
    queryFn: () => api.call(api.client.GET("/fiscal/tributacoes", { params: { query: { q: q || undefined, per_page: 200 } } })),
  });
  const invalidar = () => (qc.invalidateQueries({ queryKey: ["fiscal-grupos-aux"] }), qc.invalidateQueries({ queryKey: ["fiscal-grupos"] }));
  const aberto = useRef<TribEdit | null>(null);
  const abrir = (g?: Grupo, somenteLeitura = false) => {
    setErros({});
    setSel(0);
    setAba("icms");
    const inicial: TribEdit = g
      ? { id: g.id, versao: g.atualizado_em, nome: g.nome, regras: structuredClone(g.regras), somenteLeitura }
      : { nome: "", regras: [regraVazia()] };
    aberto.current = inicial;
    setSnap(JSON.stringify({ nome: inicial.nome, regras: inicial.regras }));
    setEdit(inicial);
  };
  const fechar = () => {
    setEdit(null);
    setErros({});
    setSel(0);
    setAba("icms");
    setSnap("");
  };
  useEffect(() => {
    if (!edit?.id || edit !== aberto.current) return;
    const atual = lista.data?.items.find((x) => x.id === edit.id);
    if (atual && atual.atualizado_em !== edit.versao) abrir(atual, edit.somenteLeitura);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reabre só quando a lista chega com versão nova
  }, [lista.data]);

  /** No celular só uma regra e uma aba aparecem: abre as do primeiro campo recusado pelo servidor. */
  const mostrarRegraDoErro = (campos: string[]) => {
    const [, indice, parte] = campos.map((k) => /^regras\[(\d+)\]\.(\w+)/.exec(k)).find(Boolean) ?? [];
    if (!indice) return;
    setSel(Number(indice));
    setAba(parte === "ufs" ? "estados" : parte === "ipi" || parte === "pis" || parte === "cofins" || parte === "ibscbs" ? parte : "icms");
  };

  const { executar: salvar, ocupado } = useAcaoUnicaDaTela("fiscal-aux-trib:salvar", async () => {
    if (!edit) return;
    try {
      const body = { nome: edit.nome, regras: edit.regras, versao: edit.versao };
      if (edit.id) await api.call(api.client.PUT("/fiscal/tributacoes/{id}", { params: { path: { id: edit.id } }, body }));
      else await api.call(api.client.POST("/fiscal/tributacoes", { body }));
      toast(edit.id ? "Grupo atualizado" : "Grupo criado");
      fechar();
      invalidar();
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        if (celular) mostrarRegraDoErro(Object.keys(e.fields));
        toast(Object.values(e.fields)[0] ?? e.message, "erro", acaoConflitoDeEdicao(e));
      } else toast("Não foi possível salvar.", "erro");
    }
  });

  const { executar: executarExclusao, ocupado: excluindo } = useAcaoUnicaDaTela("fiscal-aux-trib:excluir", async (g: Grupo) => {
    try {
      await api.call(api.client.DELETE("/fiscal/tributacoes/{id}", { params: { path: { id: g.id } } }));
      toast("Grupo excluído");
      invalidar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  });

  const excluir = async (g: Grupo) => {
    if (!(await confirm("Excluir o grupo?", `«${g.nome}» será removido da lista. Grupos usados por naturezas ou produtos não podem ser excluídos.`, "Excluir", true, "Cancelar", celular))) return;
    await executarExclusao(g);
  };

  const setR = (p: Partial<Regra>) => edit && setEdit({ ...edit, regras: edit.regras.map((x, i) => (i === sel ? { ...x, ...p } : x)) });
  const sujo = !!edit && !edit.somenteLeitura && JSON.stringify({ nome: edit.nome, regras: edit.regras }) !== snap;

  return { can, config, q, setQ, edit, setEdit, sel, setSel, aba, setAba, erros, lista, abrir, fechar, salvar, ocupado, excluir, excluindo, setR, sujo, node };
}

// ---------- Regras por NCM ----------

export type RegraNCMItem = Schemas["RegraNCM"];
export type EdicaoNCM = { id?: string; versao?: string; ncm: string; regras: Schemas["RegraFiscal"][] };

export const errosDoEditorNCM = (erros: Record<string, string>) =>
  Object.fromEntries(Object.entries(erros).map(([k, v]) => [k.replace(/^regras\[/, "regras_fiscais["), v]));

export function useRegrasNCMAux(celular = false) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  // erro-silencioso: quem usa o hook exibe ErroApoio
  const recursos = useRecursosNFe();
  const [q, setQ] = useEstadoDaTela("fiscal-aux-ncm:q", "");
  const [edit, setEdit] = useEstadoDaTela<EdicaoNCM | null>("fiscal-aux-ncm:edit", null);
  const [snap, setSnap] = useEstadoDaTela("fiscal-aux-ncm:snap", "");
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("fiscal-aux-ncm:erros", {});
  const lista = useListaPaginada(["fiscal-regras-ncm", q], (page, per_page) =>
    api.call(api.client.GET("/fiscal/regras-ncm", { params: { query: { q: q || undefined, page, per_page } } })),
  );
  const invalidar = () => qc.invalidateQueries({ queryKey: ["fiscal-regras-ncm"] });
  const abrir = (r?: RegraNCMItem) => {
    setErros({});
    const inicial: EdicaoNCM = r
      ? { id: r.id, versao: r.atualizado_em, ncm: r.ncm, regras: structuredClone(r.regras) }
      : { ncm: "", regras: [{ grupo_tributacao: "" }] };
    setSnap(JSON.stringify({ ncm: inicial.ncm, regras: inicial.regras }));
    setEdit(inicial);
  };
  const fechar = () => {
    setEdit(null);
    setErros({});
    setSnap("");
  };

  const { executar: salvar, ocupado } = useAcaoUnicaDaTela("fiscal-aux-ncm:salvar", async () => {
    if (!edit) return;
    setErros({});
    try {
      const body = { ncm: edit.ncm, regras: edit.regras, versao: edit.versao };
      const r = edit.id
        ? await api.call(api.client.PUT("/fiscal/regras-ncm/{id}", { params: { path: { id: edit.id } }, body }))
        : await api.call(api.client.POST("/fiscal/regras-ncm", { body }));
      toast(r.avisos?.length ? r.avisos.join(" ") : edit.id ? "Regra atualizada" : "Regra criada", r.avisos?.length ? "erro" : undefined);
      fechar();
      invalidar();
    } catch (err) {
      if (err instanceof ApiError) {
        setErros(err.fields);
        toast(msgCampos(err), "erro", acaoConflitoDeEdicao(err));
      } else toast("Não foi possível salvar.", "erro");
    }
  });

  const { executar: executarExclusao, ocupado: excluindo } = useAcaoUnicaDaTela("fiscal-aux-ncm:excluir", async (r: RegraNCMItem) => {
    try {
      await api.call(api.client.DELETE("/fiscal/regras-ncm/{id}", { params: { path: { id: r.id } } }));
      toast("Regra excluída");
      invalidar();
    } catch (err) {
      toast(msgErroSimples(err, "Não foi possível excluir."), "erro");
    }
  });

  const excluir = async (r: RegraNCMItem) => {
    if (!(await confirm("Excluir a regra do NCM?", `Os produtos do NCM ${r.ncm.replace(/^(\d{4})(\d{2})(\d{2})$/, "$1.$2.$3")} sem regra própria passam a seguir a natureza de operação.`, "Excluir", true, "Cancelar", celular))) return;
    await executarExclusao(r);
  };

  const sujo = !!edit && JSON.stringify({ ncm: edit.ncm, regras: edit.regras }) !== snap;
  return { can, recursos, q, setQ, edit, setEdit, erros, lista, abrir, fechar, salvar, ocupado, excluir, excluindo, sujo, node };
}

// ---------- Intermediadores ----------

export type EdicaoIntermed = Schemas["IntermediadorInput"] & { id?: string };
const intermedVazio = (): EdicaoIntermed => ({ nome: "", cnpj: "", id_cad_int_tran: "", canal: "" });

export function useIntermediadoresAux(celular = false) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [q, setQ] = useEstadoDaTela("fiscal-aux-interm:q", "");
  const [edit, setEdit] = useEstadoDaTela<EdicaoIntermed | null>("fiscal-aux-interm:edit", null);
  const [snap, setSnap] = useEstadoDaTela("fiscal-aux-interm:snap", "");
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("fiscal-aux-interm:erros", {});
  const lista = useListaPaginada(["fiscal-intermediadores-aux", q], (page, per_page) =>
    api.call(api.client.GET("/fiscal/intermediadores", { params: { query: { q: q || undefined, page, per_page } } })),
  );
  const invalidar = () => (qc.invalidateQueries({ queryKey: ["fiscal-intermediadores-aux"] }), qc.invalidateQueries({ queryKey: ["fiscal-intermediadores"] }));
  const editRef = useRef(edit);
  editRef.current = edit;
  const escritor = useEscritor<EdicaoIntermed>(editRef, (m) => setEdit((a) => a && { ...a, ...m }));
  const consulta = useCnpjAuto({
    aoAchar: (receita) => void escritor.preencher({ nome: normalizarReceita(receita).fantasia }),
    aoSair: () => escritor.desfazer("documento"),
  });
  const abrir = (i?: Intermediador) => {
    setErros({});
    escritor.esquecer();
    consulta.esquecer();
    const inicial: EdicaoIntermed = i
      ? { id: i.id, versao: i.atualizado_em, nome: i.nome, cnpj: maskCNPJ(i.cnpj), id_cad_int_tran: i.id_cad_int_tran, canal: i.canal }
      : intermedVazio();
    setSnap(JSON.stringify(inicial));
    setEdit(inicial);
  };
  const fechar = () => {
    setEdit(null);
    setErros({});
    setSnap("");
    escritor.esquecer();
    consulta.esquecer();
  };

  const { executar: salvar, ocupado } = useAcaoUnicaDaTela("fiscal-aux-interm:salvar", async () => {
    if (!edit) return;
    const e: Record<string, string> = {};
    if (!edit.nome.trim()) e.nome = "Informe o nome do intermediador.";
    if (!validarCNPJ(edit.cnpj)) e.cnpj = "CNPJ inválido.";
    if (edit.id_cad_int_tran.trim().length < 2) e.id_cad_int_tran = "Informe o identificador (2 a 60 caracteres).";
    setErros(e);
    if (Object.keys(e).length) return;
    try {
      const body = { nome: edit.nome.trim(), cnpj: limparCNPJ(edit.cnpj), id_cad_int_tran: edit.id_cad_int_tran.trim(), canal: edit.canal?.trim() || undefined, versao: edit.versao };
      if (edit.id) await api.call(api.client.PUT("/fiscal/intermediadores/{id}", { params: { path: { id: edit.id } }, body }));
      else await api.call(api.client.POST("/fiscal/intermediadores", { body }));
      toast(edit.id ? "Intermediador atualizado" : "Intermediador criado");
      fechar();
      invalidar();
    } catch (err) {
      if (err instanceof ApiError) {
        setErros(err.fields);
        toast(Object.values(err.fields)[0] ?? err.message, "erro", acaoConflitoDeEdicao(err));
      } else toast("Não foi possível salvar.", "erro");
    }
  });

  const { executar: executarExclusao, ocupado: excluindo } = useAcaoUnicaDaTela("fiscal-aux-interm:excluir", async (i: Intermediador) => {
    try {
      await api.call(api.client.DELETE("/fiscal/intermediadores/{id}", { params: { path: { id: i.id } } }));
      toast("Intermediador excluído");
      invalidar();
    } catch (err) {
      toast(msgErroSimples(err, "Não foi possível excluir."), "erro");
    }
  });

  const excluir = async (i: Intermediador) => {
    if (!(await confirm("Excluir o intermediador?", `«${i.nome}» será removido da lista. Intermediador usado em notas não pode ser excluído.`, "Excluir", true, "Cancelar", celular))) return;
    await executarExclusao(i);
  };

  const sujo = !!edit && JSON.stringify(edit) !== snap;
  return { can, q, setQ, edit, setEdit, erros, lista, consulta, abrir, fechar, salvar, ocupado, excluir, excluindo, sujo, node };
}

// ---------- Certificado digital A1 ----------

/**
 * Segurança (CEL-15B): a senha do certificado A1 é segredo e NUNCA vai para `useEstadoDaTela`,
 * nunca é registrada em log e nunca é exibida de volta; fica apenas em `useState("")` local e é limpa ao enviar ou desmontar.
 */
export function useCertificadoAux({ lojaId, versao, aoSalvar }: { lojaId?: string; versao?: string; aoSalvar?: (atual: string) => void } = {}, celular = false) {
  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  const { confirm, node } = useConfirm();
  const loja = useLojaDoFormulario(lojaId);
  // erro-silencioso: quem usa o hook trata a falha com estadoDaLista + ErroCarregar
  const cfg = useConfigFiscal(loja);
  // o arquivo escolhido sobrevive à troca de vista (girar o aparelho); a senha não, por ser segredo
  const [arquivo, setArquivo] = useEstadoDaTela<File | null>(`fiscal-cert:arquivo:${loja}`, null);
  useEffect(() => {
    const eraCelular = modoUIAgora() === "celular";
    return () => {
      // saiu da aba (ou trocou de loja): esquece o arquivo; saiu porque a vista trocou: mantém
      if ((modoUIAgora() === "celular") === eraCelular) setArquivo(null);
    };
  }, [setArquivo]);
  const [senha, setSenha] = useState("");
  const [erro, setErro] = useState("");

  const { executar: enviar, ocupado: enviando } = useAcaoUnicaDaTela(`fiscal-cert:enviar:${loja}`, async () => {
    if (!arquivo) return setErro("Selecione o arquivo do certificado (.pfx ou .p12).");
    setErro("");
    try {
      const enviado = await enviarCertificadoA1(loja, arquivo, senha, versao ?? cfg.data?.atualizado_em);
      aoSalvar?.(enviado.atualizado_em);
      setArquivo(null);
      setSenha("");
      toast("Certificado enviado e armazenado criptografado");
      qc.invalidateQueries({ queryKey: ["fiscal-config"] });
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) {
          toast(e.message, "erro", acao);
          return;
        }
      }
      setErro(msgErroCampo(e, ["arquivo"], "Não foi possível enviar o certificado."));
    }
  });

  const { executar: executarRemocao, ocupado: removendo } = useAcaoUnicaDaTela(`fiscal-cert:remover:${loja}`, async () => {
    try {
      const { response } = await api.callResposta(api.client.DELETE("/fiscal/certificado", { params: { query: { loja_id: loja, versao: versao ?? cfg.data?.atualizado_em } } }));
      const atual = response.headers.get("X-Atualizado-Em");
      if (atual) aoSalvar?.(atual);
      toast("Certificado removido");
      qc.invalidateQueries({ queryKey: ["fiscal-config"] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível remover."), "erro", acaoDoConflito(e));
    }
  });

  const remover = async () => {
    if (!(await confirm("Remover o certificado?", "Após a remoção, não é mantida cópia do certificado. Será necessário enviá-lo novamente para emitir notas.", "Remover", true, "Cancelar", celular))) return;
    await executarRemocao();
  };

  return { can, loja, cfg, falhou: cfg.isError, arquivo, setArquivo, senha, setSenha, enviando, removendo, erro, enviar, remover, node };
}
