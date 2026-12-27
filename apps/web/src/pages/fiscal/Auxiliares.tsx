import { useLinhasComId } from "../../lib/useLinhasComId";
import { msgErroCampo, msgErroSimples, msgCampos } from "../../lib/erro";
import { CidadeInput } from "../../ui/CidadeInput";
import { CampoCFOP } from "../../ui/CodigosOficiais";
import { acaoConflitoDeEdicao, acaoDoConflito } from "../../lib/versao-edicao";
import { RAIZ_ASSISTENTE, useIrParaErro } from "../../lib/ir-para-erro";
import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { Briefcase, Buildings, CheckCircle, ClipboardText, DownloadSimple, Eye, FileText, Info, MapPin, PencilSimple, Plus, Receipt, ShieldCheck, Trash, UploadSimple, Warning, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useId, useRef, useState } from "react";
import { normalizarReceita, useCnpjAuto } from "../../lib/consulta-cnpj";
import { useCepAuto } from "../../lib/consulta-cep";
import { comCodigoDaCidade } from "../../lib/consulta-cep-mapa";
import { BLOCO_ENDERECO, mesmoTexto } from "../../lib/auto-consulta";
import { useEscritor } from "../../lib/useEscritor";
import { CnpjStatus } from "../../ui/CnpjStatus";
import { dataHoraBR, digits, docAlfa, formatDoc, limparCNPJ, contagem } from "../../lib/format";
import { api, useCan, useLojaDoFormulario, useMe } from "../../lib/session";
import { Assistente, useEtapas } from "../../ui/Assistente";
import { Empty, Field, Input, Modal, Select, Spinner, Switch, Tabs, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { SenhaInput } from "../../ui/SenhaInput";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { ORIGENS } from "../itens/comum";
import { Bloco } from "../cadastros/PessoaEtapas";
import { Homologacao, ResultadoChecagem } from "./Homologacao";
import { ambientesQR, QRCodeNFCe, versaoQR, type AmbienteNFCe } from "./QRCodeNFCe";
import { ProntidaoVinculo } from "./ProntidaoVinculo";
import { Intermediadores } from "./Intermediadores";
import { ModelosEmailNota } from "./ModelosEmailNota";
import { RecursosNFe } from "./RecursosNFe";
import { RegrasNCM } from "./RegrasNCM";
import { ATENDIMENTOS, ATIVIDADES_SN, CSOSN_ICMS, CST_ICMS, CST_IBSCBS, CST_IPI, CST_PISCOFINS, FINALIDADES, FiscalTabs, PADROES_NATUREZA, REGIMES, rotuloPadrao, useConfigFiscal, useGruposTrib, type Grupo, type Natureza, type Regra } from "./comum";
import { ChaveServidorReserva } from "./svc";
import { UFS } from "../../lib/uf";
import { corpoSalvarConfig, dadosDaConfig, enviarCertificadoA1 } from "./config-corpo";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

// aba à parte: a tela de impostos já estava no teto de tamanho do grupo «formularios»
const TransacoesPagamento = lazy(() => import("./TransacoesPagamento").then((m) => ({ default: m.TransacoesPagamento })));

// ---------- Naturezas de operação ----------

type NatInput = Schemas["NaturezaOperacaoInput"];
type PadraoLoja = Schemas["NaturezaPadraoLoja"]["padrao"];
const natVazia = (lojas: string[]): NatInput => ({ nome: "", padrao: "", tipo: "saida", finalidade: 1, consumidor_final: false, atendimento: 0, grupo_id: "", cfop_interno: "", cfop_interestadual: "", info_complementar: "", lojas });

/** Antes de salvar o nome novo: quantas regras fiscais (que citam a natureza pelo nome) vão junto. Só a caixa não muda nada. */
function avisoRegras(natureza: Natureza | undefined, nome: string): string | undefined {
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

export function Naturezas() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const { confirm, node } = useConfirm();
  const [q, setQ] = useState("");
  const [edit, setEdit] = useState<{ id?: string; v: NatInput; somenteLeitura?: boolean } | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const lista = useQuery({ queryKey: ["fiscal-naturezas-aux", q], queryFn: () => api.call(api.client.GET("/fiscal/naturezas", { params: { query: { q: q || undefined, per_page: 200 } } })) });
  const grupos = useGruposTrib();
  const lojas = me.data?.lojas ?? [];
  const invalidar = () => (qc.invalidateQueries({ queryKey: ["fiscal-naturezas-aux"] }), qc.invalidateQueries({ queryKey: ["fiscal-naturezas"] }), qc.invalidateQueries({ queryKey: ["fiscal-grupos"] }));
  const aberto = useRef<typeof edit>(null);
  const abrir = (n?: Natureza, somenteLeitura = false) => {
    setErros({});
    const inicial: NonNullable<typeof edit> = n ? { id: n.id, somenteLeitura, v: { versao: n.atualizado_em, nome: n.nome, padrao: n.padrao ?? "", tipo: n.tipo, finalidade: n.finalidade, consumidor_final: n.consumidor_final, atendimento: n.atendimento, grupo_id: n.grupo_id, cfop_interno: n.cfop_interno, cfop_interestadual: n.cfop_interestadual, info_complementar: n.info_complementar ?? "", lojas: n.lojas, padroes_por_loja: n.padroes_por_loja ?? [] } } : { v: natVazia(lojas.map((l) => l.id)) };
    aberto.current = inicial;
    setEdit(inicial);
  };
  useEffect(() => {
    if (!edit?.id || edit !== aberto.current) return;
    const atual = lista.data?.items.find((x) => x.id === edit.id);
    if (atual && atual.atualizado_em !== edit.v.versao) abrir(atual, edit.somenteLeitura);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reabre só quando a lista chega com versão nova; edit e abrir não podem disparar
  }, [lista.data]);
  const salvar = async () => {
    if (!edit) return;
    try {
      if (edit.id) await api.call(api.client.PUT("/fiscal/naturezas/{id}", { params: { path: { id: edit.id } }, body: edit.v }));
      else await api.call(api.client.POST("/fiscal/naturezas", { body: edit.v }));
      toast(edit.id ? "Natureza atualizada" : "Natureza criada");
      setEdit(null);
      invalidar();
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));
      } else toast("Não foi possível salvar.", "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  const excluir = async (n: Natureza) => {
    if (!(await confirm("Excluir a natureza?", `«${n.nome}» será removida da lista. Naturezas usadas em notas ou em regras fiscais não podem ser excluídas.`, "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/fiscal/naturezas/{id}", { params: { path: { id: n.id } } }));
      toast("Natureza excluída");
      invalidar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  const v = edit?.v;
  const set = (p: Partial<NatInput>) => edit && setEdit({ ...edit, v: { ...edit.v, ...p } });
  const ro = !!edit?.somenteLeitura;
  const gravada = lista.data?.items.find((n) => n.id === edit?.id);
  const idNome = useId();
  const aviso = v ? avisoRegras(gravada, v.nome) : undefined;
  return (
    <>
      <div className="fis-banner">
        A natureza define a operação registrada pela nota (venda, devolução, remessa) e a tributação e os CFOPs correspondentes.
        {can("fiscal.auxiliares.criar") && (
          <button className="btn primary" onClick={() => abrir()} data-testid="nova-natureza">
            <Plus className="ic" />
            Nova natureza de operação
          </button>
        )}
      </div>
      <div className="toolbar">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar natureza" placeholder="Buscar por nome"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/fiscal/naturezas", { params: { query: { q: t, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (n) => ({ titulo: n.nome, detalhe: [n.cfop_interno && `CFOP ${n.cfop_interno}`, n.grupo_nome].filter(Boolean).join(" · ") }),
            abrir: (n) => abrir(n, !can("fiscal.auxiliares.editar")),
          }}
        />
      </div>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as naturezas de operação"
      >
        <div className="table-wrap">
          <TabelaResponsiva rotulo="Naturezas de operações" semEnvoltorioDesktop><table>
            <thead>
              <tr>
                <th>Nome</th>
                <th>Padrão</th>
                <th>Tributação</th>
                <th>CFOP (interno · interestadual)</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {(lista.data?.items ?? []).map((n) => (
                <tr key={n.id} data-testid="linha-natureza">
                  <td>
                    <b>{n.nome}</b>
                  </td>
                  <td>{n.padrao ? <span className="pill-t" style={{ marginLeft: 0 }}>{rotuloPadrao(n.padrao)}</span> : <span className="muted">—</span>}</td>
                  <td>{n.grupo_nome}</td>
                  <td className="mono">
                    {n.cfop_interno} · {n.cfop_interestadual}
                  </td>
                  <td>
                    <div className="row-act">
                      <button className="icon-btn" onClick={() => abrir(n, true)} aria-label={`Ver ${n.nome}`}>
                        <Eye className="ic" />
                      </button>
                      {can("fiscal.auxiliares.editar") && (
                        <button className="icon-btn" onClick={() => abrir(n)} aria-label={`Editar ${n.nome}`}>
                          <PencilSimple className="ic" />
                        </button>
                      )}
                      {can("fiscal.auxiliares.excluir") && (
                        <button className="icon-btn" onClick={() => excluir(n)} aria-label={`Excluir ${n.nome}`}>
                          <Trash className="ic" />
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table></TabelaResponsiva>
        </div>
      </CorpoDaLista>
      <div className="table-foot">
        <span>
          Registros · <b>{lista.data?.total ?? 0}</b> no total
        </span>
      </div>
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        title={ro ? "Natureza de operação" : edit?.id ? "Editar natureza de operação" : "Nova natureza de operação"}
        wide
        footer={
          ro ? (
            <button className="btn" onClick={() => setEdit(null)}>
              Fechar
            </button>
          ) : (
            <>
              <button className="btn ghost" onClick={() => setEdit(null)}>
                Cancelar
              </button>
              <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-natureza">
                {edit?.id ? "Atualizar" : "Cadastrar"}
              </button>
            </>
          )
        }
      >
        {v && (
          <fieldset disabled={ro} style={{ border: 0, padding: 0, margin: 0 }}>
            <h4 style={{ margin: "0 0 8px" }}>Dados da natureza</h4>
            <span className="sr-only" role="status">{aviso}</span>{/* anuncia o aviso que o campo Nome mostra */}
            <div className="fis-modal-grid">
              <Field label="Nome" req error={erros.nome} hint={aviso} errorId={idNome}>
                <Input value={v.nome} onChange={(e) => set({ nome: e.target.value })} aria-label="Nome da natureza" aria-describedby={aviso ? idNome : undefined} />
              </Field>
              <Field label="Padrão" hint="Padrão da empresa quando a loja não tem um próprio">
                <Select value={v.padrao ?? ""} onChange={(e) => set({ padrao: e.target.value as "venda" })} options={PADROES_NATUREZA} aria-label="Padrão" />
              </Field>
              <Field label="Tipo" req>
                <Select value={v.tipo} onChange={(e) => set({ tipo: e.target.value as "saida" })} options={[{ value: "saida", label: "Saída" }, { value: "entrada", label: "Entrada" }]} aria-label="Tipo" />
              </Field>
              <Field label="Finalidade de emissão" req>
                <Select value={String(v.finalidade)} onChange={(e) => set({ finalidade: Number(e.target.value) as 1 })} options={FINALIDADES} aria-label="Finalidade" />
              </Field>
              <Field label="Consumidor final" req>
                <Select value={v.consumidor_final ? "1" : "0"} onChange={(e) => set({ consumidor_final: e.target.value === "1" })} options={[{ value: "1", label: "Sim" }, { value: "0", label: "Não" }]} aria-label="Consumidor final" />
              </Field>
              <Field label="Tipo de atendimento" req>
                <Select value={String(v.atendimento)} onChange={(e) => set({ atendimento: Number(e.target.value) })} options={ATENDIMENTOS} aria-label="Atendimento" />
              </Field>
            </div>
            <h4 style={{ margin: "16px 0 8px" }}>Regras fiscais</h4>
            <div className="fis-modal-grid">
              <Field label="Grupo de tributação" req error={erros.grupo_id}>
                <Select value={v.grupo_id} onChange={(e) => set({ grupo_id: e.target.value })} placeholder="Selecione o grupo" options={(grupos.data ?? []).map((g) => ({ value: g.id, label: g.nome }))} aria-label="Grupo de tributação" />
                <ErroApoio consultas={[[grupos, OQUE.gruposTrib]]} />
              </Field>
              <Field label="CFOP interno" req error={erros.cfop_interno} como="div">
                <CampoCFOP titulo="Buscar CFOP na tabela (operação interna)" direcao={v.tipo} onEscolher={(cfop_interno) => set({ cfop_interno })}>
                  <Input value={v.cfop_interno} maxLength={4} onChange={(e) => set({ cfop_interno: digits(e.target.value) })} aria-label="CFOP interno" />
                </CampoCFOP>
              </Field>
              <Field label="CFOP interestadual" req error={erros.cfop_interestadual} como="div">
                <CampoCFOP titulo="Buscar CFOP na tabela (operação interestadual)" direcao={v.tipo} onEscolher={(cfop_interestadual) => set({ cfop_interestadual })}>
                  <Input value={v.cfop_interestadual} maxLength={4} onChange={(e) => set({ cfop_interestadual: digits(e.target.value) })} aria-label="CFOP interestadual" />
                </CampoCFOP>
              </Field>
            </div>
            <h4 style={{ margin: "16px 0 8px" }}>Informações complementares</h4>
            <textarea rows={3} style={{ width: "100%" }} value={v.info_complementar ?? ""} onChange={(e) => set({ info_complementar: e.target.value })} aria-label="Informações complementares da natureza" />
            <h4 style={{ margin: "16px 0 8px" }}>
              Lojas da natureza{" "}
              <small className="muted">
                {v.lojas.length} de {lojas.length} selecionadas
              </small>
            </h4>
            {erros.lojas && <small className="err">{erros.lojas}</small>}
            <div className="fis-lojas">
              {lojas.map((l) => (
                <label key={l.id}>
                  <input type="checkbox" checked={v.lojas.includes(l.id)} onChange={(e) => set(e.target.checked ? { lojas: [...v.lojas, l.id] } : {
                    lojas: v.lojas.filter((x) => x !== l.id),
                    padroes_por_loja: (v.padroes_por_loja ?? []).filter((x) => x.loja_id !== l.id),
                  })} />
                  <span>
                    {l.nome}
                    <small>{v.lojas.includes(l.id) ? "Disponível nesta loja" : "Não disponível"}</small>
                  </span>
                </label>
              ))}
            </div>
            {lojas.some((l) => v.lojas.includes(l.id)) && (
              <>
                <h4 style={{ margin: "16px 0 8px" }}>Padrões por loja</h4>
                {erros.padroes_por_loja && <small className="err">{erros.padroes_por_loja}</small>}
                <div className="fis-modal-grid">
                  {lojas.filter((l) => v.lojas.includes(l.id)).map((l) => (
                    <Field key={l.id} label={l.nome}>
                      <Select
                        aria-label={`Padrão em ${l.nome}`}
                        options={PADROES_NATUREZA}
                        value={v.padroes_por_loja?.find((x) => x.loja_id === l.id)?.padrao ?? ""}
                        onChange={(e) => {
                          const padrao = e.target.value as PadraoLoja | "";
                          const demais = (v.padroes_por_loja ?? []).filter((x) => x.loja_id !== l.id);
                          set({ padroes_por_loja: padrao ? [...demais, { loja_id: l.id, padrao }] : demais });
                        }}
                      />
                    </Field>
                  ))}
                </div>
              </>
            )}
          </fieldset>
        )}
      </Modal>
      {node}
    </>
  );
}

/** O que falta a loja fazer para a virada de 2027 (PIS/Cofins extintos, IBS e CBS na nota). A API decide o texto. */
function AvisoVirada({ avisos }: { avisos?: string[] | null }) {
  if (!avisos?.length) return null;
  return (
    <div className="note warn fis-aviso" style={{ marginBottom: 14 }} role="status" data-testid="aviso-virada">
      {avisos.map((a) => (
        <span key={a}>{a}</span>
      ))}
    </div>
  );
}

// ---------- Grupos de tributação ----------

const regraVazia = (ufs: string[] = []): Regra => ({
  ufs,
  icms: { situacao: "102", origem: 0 },
  ipi: { situacao: "" },
  pis: { situacao: "49" },
  cofins: { situacao: "49" },
  // Alíquotas vazias: a nota usa as oficiais da data (2026 de teste; de 2027 em diante as da lei).
  ibscbs: { situacao: "000", classificacao: "000001", cbs: {}, ibs_estadual: {}, ibs_municipal: {} },
});

type AbaTrib = "icms" | "ipi" | "pis" | "cofins" | "ibscbs" | "estados";
const COM_ICMS_PROPRIO = ["00", "10", "20", "51", "70", "90", "900"];
const COM_REDUCAO = ["20", "51", "70", "90", "900"];
const COM_ST = ["10", "30", "70", "90", "201", "202", "203", "900", "60", "500"];
const COM_CREDITO = ["101", "201", "900"];

export function Tributacoes() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const config = useConfigFiscal();
  const { confirm, node } = useConfirm();
  const [q, setQ] = useState("");
  const [edit, setEdit] = useState<{ id?: string; versao?: string; nome: string; regras: Regra[]; somenteLeitura?: boolean } | null>(null);
  const [sel, setSel] = useState(0);
  const [aba, setAba] = useState<AbaTrib>("icms");
  const [erros, setErros] = useState<Record<string, string>>({});
  const lista = useQuery({ queryKey: ["fiscal-grupos-aux", q], queryFn: () => api.call(api.client.GET("/fiscal/tributacoes", { params: { query: { q: q || undefined, per_page: 200 } } })) });
  const invalidar = () => (qc.invalidateQueries({ queryKey: ["fiscal-grupos-aux"] }), qc.invalidateQueries({ queryKey: ["fiscal-grupos"] }));
  const aberto = useRef<typeof edit>(null);
  const abrir = (g?: Grupo, somenteLeitura = false) => {
    setErros({});
    setSel(0);
    setAba("icms");
    const inicial: NonNullable<typeof edit> = g ? { id: g.id, versao: g.atualizado_em, nome: g.nome, regras: structuredClone(g.regras), somenteLeitura } : { nome: "", regras: [regraVazia()] };
    aberto.current = inicial;
    setEdit(inicial);
  };
  useEffect(() => {
    if (!edit?.id || edit !== aberto.current) return;
    const atual = lista.data?.items.find((x) => x.id === edit.id);
    if (atual && atual.atualizado_em !== edit.versao) abrir(atual, edit.somenteLeitura);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reabre só quando a lista chega com versão nova; edit e abrir não podem disparar
  }, [lista.data]);
  const salvar = async () => {
    if (!edit) return;
    try {
      const body = { nome: edit.nome, regras: edit.regras, versao: edit.versao };
      if (edit.id) await api.call(api.client.PUT("/fiscal/tributacoes/{id}", { params: { path: { id: edit.id } }, body }));
      else await api.call(api.client.POST("/fiscal/tributacoes", { body }));
      toast(edit.id ? "Grupo atualizado" : "Grupo criado");
      setEdit(null);
      invalidar();
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(Object.values(e.fields)[0] ?? e.message, "erro", acaoConflitoDeEdicao(e));
      } else toast("Não foi possível salvar.", "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  const excluir = async (g: Grupo) => {
    if (!(await confirm("Excluir o grupo?", `«${g.nome}» será removido da lista. Grupos usados por naturezas ou produtos não podem ser excluídos.`, "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/fiscal/tributacoes/{id}", { params: { path: { id: g.id } } }));
      toast("Grupo excluído");
      invalidar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  const ro = !!edit?.somenteLeitura;
  const r = edit?.regras[sel];
  const setR = (p: Partial<Regra>) => edit && setEdit({ ...edit, regras: edit.regras.map((x, i) => (i === sel ? { ...x, ...p } : x)) });
  const normal = config.data?.crt === 2 || config.data?.crt === 3;
  const simplesNacional = config.data?.crt === 1; // X-57: o Simples não informa DIFAL (ADI 5469 do STF)
  const gerais = edit?.regras.filter((x) => x.ufs.length === 0) ?? [];
  const sitICMS = r?.icms.situacao ?? "";
  const misto = edit?.regras.some((x) => x.icms.situacao.length === 2) && edit.regras.some((x) => x.icms.situacao.length === 3);
  const baseICMS = normal ? CST_ICMS : CSOSN_ICMS;
  const outroICMS = normal ? CSOSN_ICMS : CST_ICMS;
  const opsICMS = [...baseICMS, ...outroICMS.filter((o) => misto || o.value === sitICMS)];
  const pc = (k: "pis" | "cofins") =>
    r && (
      <div className="fis-modal-grid">
        <Field label="Situação tributária" req error={erros[`regras[${sel}].${k}.situacao`]}>
          <Select value={r[k].situacao} onChange={(e) => setR({ [k]: { ...r[k], situacao: e.target.value } })} placeholder="Selecione" options={CST_PISCOFINS} aria-label={`Situação do ${k.toUpperCase()}`} />
        </Field>
        <Field label="Alíquota (%)">
          <Input className="num" inputMode="decimal" value={r[k].aliquota ?? ""} onChange={(e) => setR({ [k]: { ...r[k], aliquota: e.target.value } })} aria-label={`Alíquota do ${k.toUpperCase()}`} />
        </Field>
      </div>
    );
  const p = (g: "icms", k: keyof Regra["icms"], rot: string) =>
    r && (
      <Field label={rot} error={erros[`regras[${sel}].icms.${k}`]}>
        <Input className="num" inputMode="decimal" value={String(r.icms[k] ?? "")} onChange={(e) => setR({ [g]: { ...r.icms, [k]: e.target.value } })} aria-label={rot} />
      </Field>
    );
  const bloco = (k: "cbs" | "ibs_estadual" | "ibs_municipal", titulo: string) =>
    r && (
      <div className="fis-ibs">
        <h4>{titulo}</h4>
        <div className="fis-modal-grid">
          {(["aliquota", "diferimento", "reducao"] as const).map((c) => (
            <Field key={c} label={{ aliquota: "Alíquota (%)", diferimento: "Diferimento (%)", reducao: "Redução (%)" }[c]}>
              <Input className="num" inputMode="decimal" value={r.ibscbs[k][c] ?? ""} onChange={(e) => setR({ ibscbs: { ...r.ibscbs, [k]: { ...r.ibscbs[k], [c]: e.target.value } } })} aria-label={`${titulo}: ${c}`} />
            </Field>
          ))}
        </div>
      </div>
    );

  return (
    <>
      <div className="fis-banner">
        Cada grupo reúne as regras de ICMS, IPI, PIS, COFINS e IBS/CBS que produtos, NCMs e naturezas de operação reaproveitam.
        {can("fiscal.auxiliares.criar") && (
          <button className="btn primary" onClick={() => abrir()} data-testid="novo-grupo">
            <Plus className="ic" />
            Novo grupo de tributação
          </button>
        )}
      </div>
      <ErroOpcoes q={config} oque="o regime tributário da empresa" />
      <AvisoVirada avisos={config.data?.avisos_virada} />
      <div className="toolbar">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar grupo" placeholder="Buscar por nome"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/fiscal/tributacoes", { params: { query: { q: t, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (g) => ({ titulo: g.nome }),
            abrir: (g) => abrir(g, !can("fiscal.auxiliares.editar")),
          }}
        />
      </div>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="os grupos de tributação"
      >
        <div className="table-wrap">
          <TabelaResponsiva rotulo="Tributações" semEnvoltorioDesktop><table>
            <thead>
              <tr>
                <th>Nome</th>
                <th>Regras</th>
                <th>Em uso</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {(lista.data?.items ?? []).map((g) => (
                <tr key={g.id} data-testid="linha-grupo">
                  <td>
                    <b>{g.nome}</b>
                  </td>
                  <td>
                    {g.regras.length === 1 ? "Qualquer estado" : `${g.regras.length} regras (${g.regras.filter((x) => x.ufs.length).map((x) => x.ufs.join(", ")).join(" · ")})`}
                  </td>
                  <td>
                    {contagem(g.em_naturezas, "natureza", "naturezas")} · {contagem(g.em_itens, "produto", "produtos")}
                    {g.em_regras_ncm > 0 && ` · ${contagem(g.em_regras_ncm, "regra por NCM", "regras por NCM")}`}
                  </td>
                  <td>
                    <div className="row-act">
                      <button className="icon-btn" onClick={() => abrir(g, true)} aria-label={`Ver ${g.nome}`}>
                        <Eye className="ic" />
                      </button>
                      {can("fiscal.auxiliares.editar") && (
                        <button className="icon-btn" onClick={() => abrir(g)} aria-label={`Editar ${g.nome}`}>
                          <PencilSimple className="ic" />
                        </button>
                      )}
                      {can("fiscal.auxiliares.excluir") && (
                        <button className="icon-btn" onClick={() => excluir(g)} aria-label={`Excluir ${g.nome}`}>
                          <Trash className="ic" />
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table></TabelaResponsiva>
        </div>
      </CorpoDaLista>
      <div className="table-foot">
        <span>
          Registros · <b>{lista.data?.total ?? 0}</b> no total
        </span>
      </div>
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        title={ro ? "Grupo de tributação" : edit?.id ? "Editar grupo de tributação" : "Novo grupo de tributação"}
        wide
        footer={
          ro ? (
            <button className="btn" onClick={() => setEdit(null)}>
              Fechar
            </button>
          ) : (
            <>
              <button className="btn ghost" onClick={() => setEdit(null)}>
                Cancelar
              </button>
              <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-grupo">
                {edit?.id ? "Atualizar" : "Cadastrar"}
              </button>
            </>
          )
        }
      >
        {edit && r && (
          <fieldset disabled={ro} style={{ border: 0, padding: 0, margin: 0 }}>
            <Field label="Nome do grupo" req hint="Como a regra aparece nos cadastros de produto e natureza" error={erros.nome}>
              <Input value={edit.nome} onChange={(e) => setEdit({ ...edit, nome: e.target.value })} placeholder="Ex.: Simples Nacional, Substituição tributária" aria-label="Nome do grupo" />
            </Field>
            {erros.regras && <small className="err">{erros.regras}</small>}
            <div className="fis-regras" style={{ marginTop: 14 }}>
              {edit.regras.map((x, i) => (
                <button key={i} type="button" className={`chip ${i === sel ? "on" : ""}`} onClick={() => setSel(i)}>
                  {x.ufs.length === 0 ? "Qualquer estado" : x.ufs.join(", ")}
                  {edit.regras.some((regra) => regra.icms.situacao.length !== x.icms.situacao.length) &&
                    ` · ${x.icms.situacao.length === 3 ? "CSOSN" : "CST"} ${x.icms.situacao}`}
                </button>
              ))}
              {!ro && (
                <button
                  type="button"
                  className="chip"
                  onClick={() => {
                    const doRegime = edit.regras.filter((x) => x.icms.situacao.length === (normal ? 2 : 3));
                    const usados = doRegime.flatMap((x) => x.ufs);
                    const livre = UFS.find((u) => !usados.includes(u)) ?? "AC";
                    const origem = doRegime.find((x) => x.ufs.length === 0) ?? doRegime[0];
                    const nova = origem ? { ...structuredClone(origem), ufs: [livre] } : regraVazia([livre]);
                    if (!origem && normal) nova.icms.situacao = "00";
                    setEdit({ ...edit, regras: [...edit.regras, nova] });
                    setSel(edit.regras.length);
                    setAba("estados");
                  }}
                >
                  <Plus className="ic" />
                  Regra por estado
                </button>
              )}
              {!ro && gerais.length === 1 && (
                <button
                  type="button"
                  className="chip"
                  onClick={() => {
                    const nova = regraVazia();
                    nova.icms.situacao = gerais[0].icms.situacao.length === 3 ? "00" : "102";
                    setEdit({ ...edit, regras: [...edit.regras, nova] });
                    setSel(edit.regras.length);
                    setAba("icms");
                  }}
                >
                  <Plus className="ic" />
                  Regra geral de outro regime
                </button>
              )}
              {!ro && (r.ufs.length > 0 || gerais.length > 1) && (
                <button type="button" className="chip" onClick={() => (setEdit({ ...edit, regras: edit.regras.filter((_, i) => i !== sel) }), setSel(0))}>
                  <X className="ic" />
                  Remover esta regra
                </button>
              )}
            </div>
            <Tabs
              value={aba}
              onChange={setAba}
              items={[
                { value: "icms", label: "ICMS" },
                { value: "ipi", label: "IPI" },
                { value: "pis", label: "PIS" },
                { value: "cofins", label: "COFINS" },
                { value: "ibscbs", label: "IBS/CBS" },
                { value: "estados", label: "Estados" },
              ]}
            />
            <div style={{ paddingTop: 14 }}>
              {aba === "icms" && (
                <>
                  <div className="fis-modal-grid">
                    <Field label={sitICMS.length === 2 ? "Situação tributária (CST)" : "Situação tributária (CSOSN)"} req error={erros[`regras[${sel}].icms.situacao`]}>
                      <Select value={sitICMS} onChange={(e) => setR({ icms: { ...r.icms, situacao: e.target.value } })} placeholder="Selecione" options={opsICMS} aria-label="Situação tributária do ICMS" data-testid="icms-situacao" />
                    </Field>
                    <Field label="Origem" req>
                      <Select value={String(r.icms.origem)} onChange={(e) => setR({ icms: { ...r.icms, origem: Number(e.target.value) } })} options={ORIGENS.map((o, i) => ({ value: String(i), label: o }))} aria-label="Origem" />
                    </Field>
                    {COM_ICMS_PROPRIO.includes(sitICMS) && p("icms", "aliquota", "Alíquota do ICMS (%)")}
                    {["201", "202", "203"].includes(sitICMS) && p("icms", "aliquota", "Alíquota da operação própria para dedução da ST (%)")}
                    {COM_REDUCAO.includes(sitICMS) && p("icms", "reducao", "Redução da base (%)")}
                    {COM_ST.includes(sitICMS) && p("icms", "mva", "MVA da ST (%)")}
                    {COM_ST.includes(sitICMS) && p("icms", "aliquota_st", "Alíquota do ICMS ST (%)")}
                    {COM_ST.includes(sitICMS) && p("icms", "reducao_st", "Redução da base da ST (%)")}
                    {COM_ICMS_PROPRIO.includes(sitICMS) && p("icms", "aliquota_fcp", "FCP (%)")}
                    {sitICMS === "51" && p("icms", "diferimento", "Diferimento (%)")}
                    {COM_CREDITO.includes(sitICMS) && p("icms", "aliquota_credito", "Crédito do Simples (%)")}
                  </div>
                  <label className="it" style={{ display: "flex", gap: 8 }} title={simplesNacional ? "O Simples Nacional não calcula nem informa o DIFAL (ADI 5469 do STF)" : undefined}>
                    <input type="checkbox" checked={!simplesNacional && !!r.icms.partilha_interestadual} disabled={simplesNacional} onChange={(e) => setR({ icms: { ...r.icms, partilha_interestadual: e.target.checked } })} data-testid="icms-partilha" />
                    Informar partilha de ICMS interestadual
                    {simplesNacional && <span className="muted"> (indisponível no Simples Nacional: ADI 5469 do STF)</span>}
                  </label>
                  {!simplesNacional && r.icms.partilha_interestadual && (
                    <div className="fis-modal-grid" style={{ marginTop: 10 }}>
                      {p("icms", "aliquota_destino", "Alíquota interna do destino (%)")}
                      <Field label="Base do DIFAL" hint="Única é a regra geral (LC 190/2022); dupla calcula o ICMS do destino por dentro">
                        <Select
                          value={r.icms.base_difal ?? ""}
                          onChange={(e) => setR({ icms: { ...r.icms, base_difal: (e.target.value || undefined) as "unica" | "dupla" | undefined } })}
                          options={[
                            { value: "", label: "Padrão da UF de destino (única)" },
                            { value: "unica", label: "Única" },
                            { value: "dupla", label: "Dupla" },
                          ]}
                          aria-label="Base do DIFAL"
                          data-testid="icms-base-difal"
                        />
                      </Field>
                      <label className="it" style={{ display: "flex", gap: 8 }}>
                        <input type="checkbox" checked={!!r.icms.fcp_destino_tabela} onChange={(e) => setR({ icms: { ...r.icms, fcp_destino_tabela: e.target.checked } })} />
                        Usar o FCP geral da UF de destino
                      </label>
                    </div>
                  )}
                  {["00", "20", "101", "102", "103"].includes(sitICMS) && (
                    <label className="it" style={{ display: "flex", gap: 8 }} title="Sem esta opção, o produto comprado com ICMS-ST retido é emitido com CST 60 (CSOSN 500 no Simples) e os valores da compra">
                      <input type="checkbox" checked={!!r.icms.st_retida_manual} onChange={(e) => setR({ icms: { ...r.icms, st_retida_manual: e.target.checked } })} data-testid="icms-st-retida-manual" />
                      Manter esta situação mesmo se o produto foi comprado com ICMS-ST retido (cobra o ICMS em duplicidade)
                    </label>
                  )}
                  <label className="it" style={{ display: "flex", gap: 8 }}>
                    <input type="checkbox" checked={!!r.icms.descontar_desonerado} onChange={(e) => setR({ icms: { ...r.icms, descontar_desonerado: e.target.checked } })} />
                    Descontar ICMS desonerado no total da nota
                  </label>
                  <div className="fis-modal-grid" style={{ marginTop: 10 }}>
                    <Field label="Tributos aproximados (%)" hint="Da tabela do contador (Lei 12.741); aparece nos totais da nota" error={erros[`regras[${sel}].tributos_aprox_pct`]}>
                      <Input className="num" inputMode="decimal" value={r.tributos_aprox_pct ?? ""} onChange={(e) => setR({ tributos_aprox_pct: e.target.value })} aria-label="Tributos aproximados" />
                    </Field>
                  </div>
                </>
              )}
              {aba === "ipi" && (
                <div className="fis-modal-grid">
                  <Field label="Situação tributária" error={erros[`regras[${sel}].ipi.situacao`]}>
                    <Select value={r.ipi.situacao} onChange={(e) => setR({ ipi: { ...r.ipi, situacao: e.target.value } })} options={CST_IPI} aria-label="Situação do IPI" />
                  </Field>
                  {r.ipi.situacao !== "" && (
                    <>
                      <Field label="Alíquota (%)">
                        <Input className="num" inputMode="decimal" value={r.ipi.aliquota ?? ""} onChange={(e) => setR({ ipi: { ...r.ipi, aliquota: e.target.value } })} aria-label="Alíquota do IPI" />
                      </Field>
                      <Field label="Enquadramento legal">
                        <Input value={r.ipi.enquadramento ?? ""} maxLength={3} onChange={(e) => setR({ ipi: { ...r.ipi, enquadramento: e.target.value } })} aria-label="Enquadramento do IPI" />
                      </Field>
                    </>
                  )}
                </div>
              )}
              {aba === "pis" && pc("pis")}
              {aba === "cofins" && pc("cofins")}
              {aba === "ibscbs" && (
                <>
                  <div className="note info fis-aviso" style={{ marginBottom: 10 }} data-testid="ajuda-aliquotas-ibscbs">
                    <span>Deixe a alíquota em branco para usar a oficial da data da nota:</span>
                    <ul>
                      <li>2026 (teste): CBS 0,9% e IBS 0,1%.</li>
                      <li>2027: CBS 10,4% e IBS 0,05% do estado + 0,05% do município.</li>
                      <li>2028: IBS 0,05% + 0,05%. A CBS de 2028 ainda não foi publicada: informe-a após a publicação.</li>
                    </ul>
                    <span>A partir de 2027, os 0,9% e 0,1% de 2026 armazenados na regra são ignorados; outro valor informado aqui é aplicado. No Simples Nacional a nota usa as alíquotas do PGDAS (aba Configurações), não as desta tela.</span>
                  </div>
                  <div className="fis-modal-grid">
                    <Field label="Situação tributária" req>
                      <Select value={r.ibscbs.situacao} onChange={(e) => setR({ ibscbs: { ...r.ibscbs, situacao: e.target.value } })} options={CST_IBSCBS} aria-label="Situação do IBS/CBS" />
                    </Field>
                    <Field label="Classificação tributária">
                      <Input value={r.ibscbs.classificacao ?? ""} onChange={(e) => setR({ ibscbs: { ...r.ibscbs, classificacao: e.target.value } })} aria-label="Classificação tributária" />
                    </Field>
                  </div>
                  {bloco("cbs", "Configurações do CBS")}
                  {bloco("ibs_estadual", "Configurações do IBS estadual")}
                  {bloco("ibs_municipal", "Configurações do IBS municipal")}
                </>
              )}
              {aba === "estados" &&
                (r.ufs.length === 0 && edit.regras.length === 1 ? (
                  <p className="muted">Esta regra vale para qualquer estado de destino. Adicione uma regra por estado para tratar UFs específicas (por exemplo, ST).</p>
                ) : r.ufs.length === 0 ? (
                  <p className="muted">Esta é a regra para qualquer estado de destino que não tenha regra própria.</p>
                ) : (
                  <>
                    <p className="muted" style={{ marginTop: 0 }}>
                      A regra vale para os estados de destino marcados.
                    </p>
                    <div className="fis-ufs">
                      {UFS.map((u) => (
                        <label key={u}>
                          <input type="checkbox" checked={r.ufs.includes(u)} onChange={(e) => setR({ ufs: e.target.checked ? [...r.ufs, u] : r.ufs.filter((x) => x !== u) })} />
                          {u}
                        </label>
                      ))}
                    </div>
                    {erros[`regras[${sel}].ufs`] && <small className="err">{erros[`regras[${sel}].ufs`]}</small>}
                  </>
                ))}
            </div>
          </fieldset>
        )}
      </Modal>
      {node}
    </>
  );
}

// ---------- Configurações fiscais ----------

type CfgInput = Schemas["FiscalConfigInput"];

const REGIMES_IBSCBS = [
  { value: "0", label: "Não informar (padrão)" },
  { value: "1", label: "1 · Simples com regime regular do IBS/CBS" },
  { value: "2", label: "2 · Simples pendente, sem regime regular" },
  { value: "3", label: "3 · Simples pendente (sublimite), sem regime regular" },
  { value: "4", label: "4 · Simples pendente, com regime regular" },
];

function AjudaSimplesRTC() {
  return (
    <details className="fiscal-rtc-ajuda">
      <summary><Info aria-hidden="true" /> Descrição das opções</summary>
      <div className="fgrid">
        <div>
          <h4>Regime do IBS/CBS</h4>
          <dl>
            <dt>Não informar (padrão)</dt>
            <dd>A empresa do Simples recolhe o IBS e a CBS dentro do Simples, no DAS. É o caso da maioria das lojas. Aplica-se também ao regime normal sem pedido pendente.</dd>
            <dt>1 · Simples com regime regular</dt>
            <dd>A empresa é do Simples, mas optou por recolher o IBS e a CBS fora dele, como no regime normal (para o cliente empresa aproveitar o crédito). Apenas o contador pode confirmar essa opção.</dd>
            <dt>2, 3 e 4 · Simples pendente</dt>
            <dd>Apenas no regime normal (CRT 3): a empresa solicitou a opção pelo Simples e a Receita ainda não respondeu. 2 = pedido comum; 3 = pedido com excesso de sublimite; 4 = pedido com opção pelo regime regular.</dd>
          </dl>
        </div>
        <div>
          <h4>Atividade do Simples</h4>
          <dl>
            <dt>01 · Revenda e industrializados</dt>
            <dd>Venda de mercadorias compradas para revender, ou de produtos que a própria empresa fabrica.</dd>
            <dt>02 · Outros bens, sem ICMS</dt>
            <dd>Venda de bens que não têm ICMS.</dd>
            <dt>03 e 04 · Zona Franca de Manaus</dt>
            <dd>Industrialização com incentivo na Zona Franca de Manaus. Apenas para indústrias da região; o contador indica o código aplicável.</dd>
            <dt>90 · Não tributável</dt>
            <dd>Operações sem venda: devolução, transferência entre lojas, remessa, bonificação.</dd>
            <dt>Não informado</dt>
            <dd>A nota é emitida sem o código. A SEFAZ aceita, mas a partir de 2027 a Receita usa este código para calcular o IBS e a CBS do Simples.</dd>
          </dl>
        </div>
      </div>
    </details>
  );
}

type PropsConfig = {
  /** Abre em etapas (assistente). Só vale com permissão de editar; sem ela cai no formulário completo, somente leitura. */
  emEtapas?: boolean;
  onEtapas?: () => void;
  onCompleto?: () => void;
  onFechar?: () => void;
};

export function Configuracoes({ emEtapas: etapasPedidas = false, onEtapas, onCompleto, onFechar }: PropsConfig = {}) {
  const toast = useToast();
  const qc = useQueryClient();
  const nav = useNavigate();
  const me = useMe();
  const can = useCan();
  const { confirm, node } = useConfirm();
  const [lojaId, setLojaId] = useState("");
  const [v, setV] = useState<CfgInput | null>(null);
  const loja = useLojaDoFormulario(lojaId, () => setV(null));
  // O formulário copia a configuração uma vez: espera a leitura atual, não a cópia que outra tela (a lista de notas) deixou no cache.
  const cfg = useConfigFiscal(loja, true);
  const idsXml = useLinhasComId();
  const [versao, setVersao] = useState<string>();
  const [base, setBase] = useState("");
  const [numeracaoOriginal, setNumeracaoOriginal] = useState<Schemas["NumeracaoSerie"][]>();
  const [ultimos, setUltimos] = useState<Record<string, number>>({});
  const [csc, setCsc] = useState({ 1: "", 2: "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const [salvo, setSalvo] = useState(false);
  // CNPJ e CEP se consultam sozinhos (CNPJ-62): só o que está vazio, ou veio da consulta anterior, é preenchido
  const vRef = useRef(v);
  vRef.current = v;
  const escritor = useEscritor<CfgInput>(vRef, (m) => setV((x) => x && { ...x, ...m }));
  const comCidade = (ibge: string) => (m: Record<string, unknown>) => (vRef.current ? (comCodigoDaCidade(vRef.current, m as Partial<CfgInput>, ibge) as Record<string, unknown>) : m);
  const [mantido, setMantido] = useState(false);
  const consulta = useCnpjAuto({
    conhecido: cfg.data?.cnpj,
    aoAchar: (receita) => {
      if (!vRef.current) return;
      const r = normalizarReceita(receita);
      const { codigo_ibge, ...end } = r.endereco;
      escritor.preencher({ razao_social: r.razao_social, fantasia: r.nome_fantasia, email: r.email, telefone: r.telefone, ...end, codigo_municipio: codigo_ibge }, [BLOCO_ENDERECO], comCidade(codigo_ibge));
      setMantido(!mesmoTexto(vRef.current?.razao_social, r.razao_social));
    },
    aoSair: () => escritor.desfazer("documento"),
  });
  const cepLoja = useCepAuto({
    aoAchar: (r, lido) => {
      if (!vRef.current || digits(vRef.current.cep) !== lido) return;
      escritor.preencherCEP(r, comCidade(r.codigo_ibge));
    },
    aoFalhar: (_, lido) => {
      if (digits(vRef.current?.cep) === lido) escritor.cepFalhou(lido);
    },
    aoSair: () => escritor.desfazer("cep"),
  });
  // formulário recarregado (outra loja, cancelar, salvo): o que as consultas tinham posto deixa de valer
  const esquecerConsultas = () => {
    escritor.esquecer();
    consulta.esquecer();
    cepLoja.esquecer();
    setMantido(false);
  };
  const estadoCnpj = consulta.estado(v?.cnpj ?? "");
  const buscando = estadoCnpj.fase === "buscando";
  const [checagem, setChecagem] = useState<Schemas["ChecagemHomologacao"] | null>(null);
  const [checando, setChecando] = useState(false);
  const [erroChecagem, setErroChecagem] = useState("");
  const editavel = can("fiscal.auxiliares.editar");
  const emEtapas = etapasPedidas && editavel;
  const sujo = !!v && (JSON.stringify(v) !== base || csc[1] !== "" || csc[2] !== "");
  const jaSalvo = salvo && !sujo;
  const t = (x?: string) => !!x?.trim();
  const irParaErro = useIrParaErro(undefined, emEtapas ? RAIZ_ASSISTENTE : undefined);
  const et = useEtapas([
    {
      id: "empresa",
      titulo: "Empresa",
      cabecalho: "Dados fiscais da loja",
      icone: <Buildings />,
      texto: "Identificam o emitente em todas as notas desta loja. Digite o CNPJ para consultar a razão social e o endereço na Receita; todos os campos podem ser alterados.",
      dicas: [{ icone: <Info />, texto: "Inscrição estadual: só números, ou ISENTO." }],
    },
    { id: "endereco", titulo: "Endereço", cabecalho: "Endereço e contato", icone: <MapPin />, texto: "Endereço do emitente e o código IBGE do município (7 números), incluído na nota." },
    {
      id: "certificado",
      titulo: "Certificado",
      cabecalho: "Certificado digital",
      icone: <ShieldCheck />,
      texto: "O certificado A1 assina as notas. É armazenado criptografado e precisa ter a mesma raiz de CNPJ da loja.",
      opcional: true,
      vazia: () => !cfg.data?.certificado,
      rotuloPular: "Configurar depois",
    },
    { id: "nfe", titulo: "NF-e", cabecalho: "Configure a NF-e", icone: <FileText />, texto: "Nota fiscal de produtos, layout 4.00. Em Homologação as notas são de teste, sem valor fiscal." },
    { id: "nfce", titulo: "NFC-e", cabecalho: "Configure a NFC-e", icone: <Receipt />, texto: "Nota do consumidor (modelo 65). O ID do token e o CSC são gerados na SEFAZ do seu estado." },
    {
      id: "nfse",
      titulo: "NFS-e",
      cabecalho: "Nota de serviços (NFS-e)",
      icone: <Briefcase />,
      texto: "A NFS-e, pelo padrão nacional, tem o próprio passo a passo. Se a loja vende apenas produtos, pule esta etapa.",
      opcional: true,
      vazia: () => true,
      rotuloPular: "Configurar depois",
    },
    {
      id: "compras",
      titulo: "Compras e XML",
      cabecalho: "Notas de compras e XML",
      icone: <DownloadSimple />,
      texto: "As notas emitidas contra o CNPJ da loja são recebidas automaticamente. Informe também quem pode baixar o XML no portal nacional, como o contador.",
      opcional: true,
      vazia: () => !!v && v.consulta_automatica !== false && v.xml_autorizados.length === 0,
    },
    { id: "revisao", titulo: "Confirmação", icone: <ClipboardText />, texto: "Confira o resumo e salve. Em seguida, são exibidas as pendências para emissão e é possível executar a pré-checagem, que não emite nada." },
  ]);
  if (cfg.data && !cfg.isFetching && !v) {
    const { numeracoes, atualizado_em } = cfg.data;
    const dados = dadosDaConfig(cfg.data);
    setV(dados);
    setVersao(atualizado_em);
    setBase(JSON.stringify({ ...dados }));
    setNumeracaoOriginal(numeracoes);
    // X-53: cada série tem o contador dela em cada ambiente; a tela troca o «último» ao trocar a série ou o ambiente.
    setUltimos(Object.fromEntries(numeracoes.map((n) => [`${n.modelo}/${n.serie}/${n.ambiente}`, n.ultimo])));
  }
  // sem isto a falha deixava o Spinner girando para sempre (TD-ERRO-LISTAS-c)
  if (!cfg.data && estadoDaLista(cfg, false) === "erro") return <ErroCarregar q={cfg} oque="as configurações fiscais" />;
  if (!cfg.data || !v) return <Spinner />;
  const configSalva = cfg.data;
  const travaQR = configSalva.qr_versao_travada;
  const emUso = v.nfce.ambiente;
  const qrEmUso = versaoQR(v.nfce, emUso, travaQR);
  const qrProducao = versaoQR(v.nfce, 1, travaQR);
  const regimeIBSCBS = v.ibscbs_regime ?? 0;
  const atividadeSN = v.atividade_sn ?? "";
  const opcaoAtividade = ATIVIDADES_SN.find((a) => a.value === atividadeSN);
  const rotuloAtividade = opcaoAtividade?.labelResumo ?? opcaoAtividade?.label;
  // Mesmas combinações de CRT e regime que RegimeIBSCBSValido e ExigeAtividadeSN na API.
  const crtSimples = v.crt === 1 || v.crt === 2;
  const exigeAtividade = crtSimples || (v.crt === 3 && regimeIBSCBS >= 2 && regimeIBSCBS <= 4);
  const opcoesRegime = REGIMES_IBSCBS.filter(({ value }) => value === "0" || (crtSimples ? value === "1" : v.crt === 3 && Number(value) >= 2));
  const rotuloRegime = REGIMES_IBSCBS[regimeIBSCBS].label;
  const dicaRegime = v.crt === 3
    ? "Apenas para empresa que solicitou a opção pelo Simples e aguarda a resposta da Receita. Em caso de dúvida, mantenha o padrão."
    : "Altere apenas se o contador confirmar que a empresa optou por recolher o IBS e a CBS fora do Simples. Aplica-se à NF-e e à NFC-e.";
  const regimeIncompativel = !opcoesRegime.some(({ value }) => value === String(regimeIBSCBS));
  const erroRegime = regimeIncompativel
    ? regimeIBSCBS === 1
      ? "O regime 1 (Simples com opção pelo regime regular do IBS/CBS) aplica-se apenas ao CRT 1 ou 2."
      : "Os regimes 2, 3 e 4 (regime normal com opção pendente pelo Simples) aplicam-se apenas ao CRT 3; para este CRT, use 0 (ou 1 no Simples com regime regular)."
    : erros.ibscbs_regime;
  const set = (p: Partial<CfgInput>) => {
    setV({ ...v, ...p });
    if (p.crt !== undefined || p.ibscbs_regime !== undefined || p.ibscbs_modo !== undefined || p.atividade_sn !== undefined) {
      setErros(({ ibscbs_regime, ibscbs_modo, atividade_sn, ...resto }) => resto);
    }
  };
  // Ao trocar a série ou o ambiente, o «último» passa a ser o do contador escolhido (0 se a série nunca foi usada).
  const ultimoAoTrocar = <P extends { serie?: number; ambiente?: number; ultimo?: number }>(modelo: 55 | 65, atual: { serie: number; ambiente: number }, p: P) => {
    const serie = p.serie ?? atual.serie;
    const ambiente = p.ambiente ?? atual.ambiente;
    const chave = `${modelo}/${serie}/${ambiente}`;
    return { chave, p: (p.ultimo === undefined && (p.serie !== undefined || p.ambiente !== undefined) ? { ...p, ultimo: ultimos[chave] ?? 0 } : p) as P };
  };
  const nfe = (p: Partial<CfgInput["nfe"]>) => {
    const q = ultimoAoTrocar(55, v.nfe, p);
    if (p.ultimo !== undefined) setUltimos({ ...ultimos, [q.chave]: p.ultimo });
    set({ nfe: { ...v.nfe, ...q.p } });
  };
  const nfce = (p: Partial<CfgInput["nfce"]>) => {
    const q = ultimoAoTrocar(65, v.nfce, p);
    if (p.ultimo !== undefined) setUltimos({ ...ultimos, [q.chave]: p.ultimo });
    set({ nfce: { ...v.nfce, ...q.p } });
    if (p.ambiente !== undefined || p.qr_versao_homologacao !== undefined || p.qr_versao_producao !== undefined) {
      setErros(({ csc_homologacao: _ch, csc_producao: _cp, "nfce.qr_versao_homologacao": _hom, "nfce.qr_versao_producao": _prod, ...resto }) => resto);
    }
  };
  const salvar = async (limparCSC?: AmbienteNFCe): Promise<boolean> => {
    const antes = configSalva.nfce;
    const atual = ambientesQR[emUso];
    const rejeitarCSC = (ambiente: AmbienteNFCe, mensagem: string) => {
      setErros({ [ambientesQR[ambiente].csc]: mensagem });
      if (emEtapas) et.irPara("nfce");
      return false;
    };
    if (limparCSC && (versaoQR(v.nfce, limparCSC, travaQR) === 2 || versaoQR(v.nfce, limparCSC) === 2)) {
      const { nome } = ambientesQR[limparCSC];
      return rejeitarCSC(limparCSC, `O QR Code de ${nome} usa o CSC na versão 2. Altere a ${nome} para a versão 3 antes de excluir.`);
    }
    if (qrEmUso === 2) {
      const temCSC = configSalva[atual.definido] || !!csc[emUso].trim();
      const legadoSemCSC = !temCSC && antes.ambiente === emUso && versaoQR(antes, emUso, travaQR) === 2;
      if (!legadoSemCSC) {
        if (!temCSC) return rejeitarCSC(emUso, "A versão 2 do QR Code usa o CSC. Informe o CSC antes de alterar a versão.");
        const token = v.nfce[atual.token]?.trim() ?? "";
        if (!/^\d+$/.test(token) || Number(token) < 1 || Number(token) > 999999) {
          return rejeitarCSC(emUso, "A versão 2 do QR Code usa o ID do token e o CSC. Informe um ID do token válido.");
        }
      }
    }
    if (!travaQR && qrProducao !== versaoQR(antes, 1)) {
      const texto = qrProducao === 3
        ? "As próximas NFC-e de Produção terão QR Code versão 3. Confira a consulta em Homologação antes de alterar. O CSC armazenado e as notas já emitidas são mantidos."
        : "As próximas NFC-e de Produção voltarão a usar o CSC. Confira se o ID do token e o CSC da loja estão corretos.";
      if (!(await confirm(`Alterar o QR Code da Produção para a versão ${qrProducao}?`, texto, `Alterar para a versão ${qrProducao}`))) return false;
    }
    if (limparCSC && qrEmUso === 3 && qrProducao === 3 && versaoQR(v.nfce, 2, travaQR) === 3) {
      if (!(await confirm(`Excluir o CSC de ${ambientesQR[limparCSC].nome}?`, "Para retornar à versão 2 ou conferir uma nota antiga desse ambiente, será necessário informar o código novamente.", "Excluir CSC", true))) return false;
    }
    if ((v.nfe.ambiente === 1 && cfg.data?.nfe.ambiente !== 1) || (v.nfce.ambiente === 1 && cfg.data?.nfce.ambiente !== 1)) {
      if (!(await confirm("Passar para Produção?", "As notas emitidas em Produção têm valor fiscal. Confirme que o certificado, a série e o CSC estão corretos.", "Passar para Produção"))) return false;
    }
    setSalvando(true);
    setErros({});
    try {
      await api.call(api.client.PUT("/fiscal/config", { params: { query: { loja_id: loja } }, body: corpoSalvarConfig({ v, antes: configSalva, versao, numeracoes: numeracaoOriginal, csc, limparCSC, travaQR }) }));
      setCsc({ 1: "", 2: "" });
      toast("Configurações fiscais salvas");
      await qc.invalidateQueries({ queryKey: ["fiscal-config"] });
      await qc.invalidateQueries({ queryKey: ["fiscal-vinculo-prontidao"] });
      esquecerConsultas();
      setV(null);
      setSalvo(true);
      return true;
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));
        irParaErro(emEtapas ? et.irParaErro : undefined);
      } else toast("Não foi possível salvar.", "erro");
      return false;
    } finally {
      setSalvando(false);
    }
  };
  const buscarCNPJ = () => {
    if (!consulta.consultar(v.cnpj)) setErros((x) => ({ ...x, cnpj: limparCNPJ(v.cnpj).length === 14 ? "CNPJ inválido. Confira os dígitos." : "Digite os 14 caracteres do CNPJ para buscar." }));
  };
  const preChecagem = async () => {
    setChecando(true);
    setErroChecagem("");
    try {
      setChecagem(await api.call(api.client.POST("/fiscal/homologacao/pre-checagem", { params: { query: { loja_id: loja } } })));
    } catch (e) {
      setErroChecagem(msgErroSimples(e, "Não foi possível verificar agora."));
    } finally {
      setChecando(false);
    }
  };
  const irNfse = async () => {
    if (sujo && !(await salvar())) return;
    nav({ to: "/fiscal/nfse/configuracoes" });
  };
  const de = (id: string) => (emEtapas ? { "data-etapa": id } : {});
  const amb = (valor: number, aoMudar: (n: number) => void, rot: string) => (
    <Field label="Ambiente" hint={valor === 1 ? "As notas emitidas têm valor fiscal." : "Notas de teste, sem valor fiscal."}>
      <Select value={String(valor)} onChange={(e) => aoMudar(Number(e.target.value))} options={[{ value: "2", label: "Homologação" }, { value: "1", label: "Produção" }]} aria-label={`Ambiente da ${rot}`} />
    </Field>
  );
  const e = (k: string) => erros[k];
  const camposEndereco = (
    <>
          <Field label="CEP" error={e("cep")}>
            <Input kind="cep" value={v.cep} onChange={(ev) => (set({ cep: ev.target.value }), cepLoja.digitou(ev.target.value))} aria-label="CEP da loja" />
          </Field>
          <Field label="Logradouro" span={2}>
            <Input value={v.logradouro} onChange={(ev) => set({ logradouro: ev.target.value })} aria-label="Logradouro da loja" />
          </Field>
          <Field label="Número">
            <Input value={v.numero} onChange={(ev) => set({ numero: ev.target.value })} aria-label="Número da loja" />
          </Field>
          <Field label="Complemento">
            <Input value={v.complemento} onChange={(ev) => set({ complemento: ev.target.value })} aria-label="Complemento da loja" />
          </Field>
          <Field label="Bairro">
            <Input value={v.bairro} onChange={(ev) => set({ bairro: ev.target.value })} aria-label="Bairro da loja" />
          </Field>
          <Field label="Cidade">
            <CidadeInput value={v.cidade} uf={v.uf} aria-label="Cidade da loja" aoTexto={(x) => set({ cidade: x, codigo_municipio: "" })} aoEscolher={(m) => set({ cidade: m.nome, uf: m.uf, codigo_municipio: m.codigo })} />
          </Field>
          <Field label="Estado" error={e("uf")}>
            <Select value={v.uf} onChange={(ev) => set({ uf: ev.target.value })} placeholder="UF" options={UFS.map((u) => ({ value: u, label: u }))} aria-label="Estado da loja" />
          </Field>
          <Field label="Código IBGE do município" hint="7 números" error={e("codigo_municipio")}>
            <Input value={v.codigo_municipio} onChange={(ev) => set({ codigo_municipio: ev.target.value })} aria-label="Código IBGE da loja" />
          </Field>
          <Field label="Telefone">
            <Input kind="telefone" value={v.telefone} onChange={(ev) => set({ telefone: ev.target.value })} aria-label="Telefone da loja" />
          </Field>
          <Field label="E-mail" span={2}>
            <Input kind="email" value={v.email} onChange={(ev) => set({ email: ev.target.value })} aria-label="E-mail da loja" />
          </Field>
    </>
  );
  const form = (
    <fieldset disabled={!editavel} style={{ border: 0, padding: 0, margin: 0 }}>
      {(me.data?.lojas.length ?? 0) > 1 && (
        <div {...de("empresa")}>
          <Field label="Loja">
            <Select value={loja} onChange={(ev) => (setLojaId(ev.target.value), setCsc({ 1: "", 2: "" }), setErros({}), setV(null), esquecerConsultas())} options={(me.data?.lojas ?? []).map((l) => ({ value: l.id, label: l.nome }))} aria-label="Loja" />
          </Field>
        </div>
      )}
      <AvisoVirada avisos={cfg.data.avisos_virada} />
      {!emEtapas && cfg.data.pendencias.length > 0 && (
        <div className="note warn fis-aviso" style={{ margin: "12px 0" }}>
          <b>Falta preencher para emitir notas nesta loja</b>
          <ul>
            {cfg.data.pendencias.map((p) => (
              <li key={p}>{p}</li>
            ))}
          </ul>
          {editavel && onEtapas && (
            <button type="button" className="btn" onClick={onEtapas} data-testid="config-fiscal-etapas">
              Configurar passo a passo
            </button>
          )}
        </div>
      )}
      <section className="fsec" {...de("empresa")}>
        <header>
          <h2>Dados fiscais da loja</h2>
          <p>Saem como emitente em todas as notas desta loja.</p>
        </header>
        <div className="fgrid g4">
          <Field label="Razão social" span={2} error={e("razao_social")}>
            <Input value={v.razao_social} onChange={(ev) => set({ razao_social: ev.target.value })} aria-label="Razão social" />
          </Field>
          <Field como="div" label="CNPJ" error={e("cnpj")}>
            <Input kind="cpfcnpj" value={formatDoc(v.cnpj)} onChange={(ev) => (set({ cnpj: limparCNPJ(ev.target.value) }), setErros(({ cnpj: _c, ...resto }) => resto), consulta.digitou(ev.target.value))} aria-label="CNPJ" />
            <CnpjStatus estado={estadoCnpj} mantido={mantido ? (emEtapas ? "Para alterar, limpe o campo e toque em «Buscar dados do CNPJ na Receita»." : "Se houve alteração, atualize os campos.") : ""} onBuscarDeNovo={buscarCNPJ} />
          </Field>
          <Field label="Nome fantasia">
            <Input value={v.fantasia} onChange={(ev) => set({ fantasia: ev.target.value })} aria-label="Nome fantasia" />
          </Field>
          <Field label="Inscrição estadual" hint="Só números ou ISENTO" error={e("ie")}>
            <Input value={v.ie} onChange={(ev) => set({ ie: ev.target.value })} aria-label="Inscrição estadual" />
          </Field>
          <Field label="Inscrição municipal">
            <Input value={v.im} onChange={(ev) => set({ im: ev.target.value })} aria-label="Inscrição municipal" />
          </Field>
          <Field label="CNAE" error={e("cnae")}>
            <Input value={v.cnae} onChange={(ev) => set({ cnae: ev.target.value })} aria-label="CNAE" />
          </Field>
          <Field label="Regime tributário (CRT)">
            <Select value={String(v.crt)} onChange={(ev) => set({ crt: Number(ev.target.value) as 1 })} options={REGIMES} aria-label="Regime tributário" />
          </Field>
          {v.crt === 3 && (
            <Field label="Lucro presumido ou real" hint="Só para o calendário de obrigações: o presumido paga IRPJ e CSLL por trimestre (jan, abr, jul e out); o real, a estimativa mensal. Se a empresa apura o lucro real por trimestre, selecione Lucro presumido para ver as datas trimestrais.">
              <Select
                value={v.regime_lucro ?? ""}
                onChange={(ev) => set({ regime_lucro: ev.target.value as "presumido" })}
                options={[
                  { value: "", label: "Não informado" },
                  { value: "presumido", label: "Lucro presumido" },
                  { value: "real", label: "Lucro real (estimativa mensal)" },
                ]}
                aria-label="Lucro presumido ou real"
              />
            </Field>
          )}
          {!emEtapas && camposEndereco}
        </div>
        {emEtapas && (
          <div style={{ marginTop: 14 }}>
            <button type="button" className="btn" onClick={buscarCNPJ} disabled={buscando} data-testid="buscar-cnpj-fiscal">
              {buscando && <Spinner label="Buscando" />}
              Buscar dados do CNPJ na Receita
            </button>
          </div>
        )}
      </section>
      {emEtapas && (
        <section className="fsec" data-etapa="endereco">
          <header>
            <h2>Endereço e contato</h2>
          </header>
          <div className="fgrid g4">{camposEndereco}</div>
        </section>
      )}
      {emEtapas && (
        <div data-etapa="certificado">
          <Certificado lojaId={loja} versao={versao} aoSalvar={setVersao} />
        </div>
      )}
      <section className="fsec" {...de("nfe")}>
        <header>
          <h2>Configure a NF-e</h2>
          <p>Nota fiscal de produtos, layout 4.00.</p>
        </header>
        <div className="fgrid g4">
          {amb(v.nfe.ambiente, (n) => nfe({ ambiente: n as 1 }), "NF-e")}
          <Field label="Última NF-e emitida" hint="Da série e do ambiente selecionados. Cada série e cada ambiente têm numeração própria." error={e("nfe.ultimo")}>
            <Input className="num" value={String(v.nfe.ultimo)} onChange={(ev) => nfe({ ultimo: Number(digits(ev.target.value)) })} aria-label="Última NF-e emitida" />
          </Field>
          <Field label="Série" error={e("nfe.serie")}>
            <Input className="num" value={String(v.nfe.serie)} onChange={(ev) => nfe({ serie: Number(digits(ev.target.value)) })} aria-label="Série da NF-e" />
          </Field>
        </div>
        {emEtapas && v.nfe.ambiente === 1 && <ProducaoAviso />}
        <div className="cfg-row">
          <div>
            <b>Excluir o ICMS da base do PIS e COFINS</b>
            <small>Não se aplica a todas as empresas: confirme com o seu contador.</small>
          </div>
          <Switch checked={v.nfe.icms_fora_base_piscofins} onChange={(x) => nfe({ icms_fora_base_piscofins: x })} label="Excluir o ICMS da base do PIS e COFINS" />
        </div>
        <div className="cfg-row">
          <div>
            <b>DANFE simplificado</b>
            <small>Libera a impressão do DANFE simplificado nas NF-e.</small>
          </div>
          <Switch checked={v.nfe.danfe_simplificado} onChange={(x) => nfe({ danfe_simplificado: x })} label="DANFE simplificado" />
        </div>
        <Field label="IBS e CBS (Reforma Tributária)" hint="Nenhum: não calcula. Informativo: calcula e exibe na nota, sem incluir no XML. Emitir: preenche o IBS e a CBS na NF-e e na NFC-e; no Simples (CRT 1 e 2), o grupo do Simples a partir de 2027, com as alíquotas do PGDAS e a atividade registradas; no excesso de sublimite (CRT 2), o IBS segue o regime regular e apenas a CBS vem do PGDAS. Confirme com o contador antes." error={e("ibscbs_modo")}>
          <Select
            value={v.ibscbs_modo ?? "informativo"}
            onChange={(ev) => set({ ibscbs_modo: ev.target.value as "nenhum" | "informativo" | "emitir" })}
            options={[
              { value: "nenhum", label: "Nenhum" },
              { value: "informativo", label: "Informativo (não incluído no XML)" },
              { value: "emitir", label: "Emitir na nota" },
            ]}
            aria-label="IBS e CBS nas notas"
          />
        </Field>
        {v.crt === 3 && (
          <div className="cfg-row">
            <div>
              <b>Valor líquido na NF-e e na NFC-e</b>
              <small>Informa o valor do produto sem tributos nas operações elegíveis do regime normal. Ative após confirmar o cálculo com seu contador.</small>
            </div>
            <Switch checked={v.valor_liquido ?? false} onChange={(x) => set({ valor_liquido: x })} label="Emitir valor líquido" />
          </div>
        )}
        <div className="cfg-row">
          <div>
            <b>Vincular pagamento à nota (grupo YC)</b>
            <small>Informa no XML a transação de pagamento (Pix, boleto, TED) iniciada antes da nota, selecionada em cada pagamento. Permanece desativado até a ativação oficial em 2027.</small>
          </div>
          <Switch checked={v.vincular_pagamento ?? false} onChange={(x) => set({ vincular_pagamento: x })} label="Vincular pagamento à nota" />
        </div>
        <ProntidaoVinculo lojaId={loja} />
        {!emEtapas && <ChaveServidorReserva />}
        {v.crt === 3 && (
          <div className="cfg-row">
            <div>
              <b>Contribuinte exclusivo de IBS/CBS (sem inscrição estadual)</b>
              <small>NF-e sem IE nem ICMS, com IBS/CBS obrigatório, autorizada na SVRS (NT 2026.007). Apenas NF-e; exige IBS/CBS em «emitir» e CNPJ. Desativado: nenhuma loja atual precisa. Ative apenas com orientação do suporte.</small>
              {v.perfil_emissor === "exclusivo_ibscbs" && (cfg.data.avisos_perfil ?? []).map((a) => <small key={a} role="status">{a}</small>)}
            </div>
            <Switch checked={v.perfil_emissor === "exclusivo_ibscbs"} onChange={(x) => set({ perfil_emissor: x ? "exclusivo_ibscbs" : "normal" })} label="Emitir como contribuinte exclusivo de IBS/CBS" />
          </div>
        )}
        <div className="fgrid g4 fiscal-rtc-grid">
          {v.crt !== 3 && <>
            <Field label="IBS do Simples (PGDAS), %" hint={v.crt === 2 ? "No excesso de sublimite, o IBS da nota é o do regime regular; este campo aplica-se apenas ao cálculo informativo." : "Alíquota efetiva a partir de 2027; vazio não calcula."} error={e("ibscbs_sn_p_ibs")}>
              <Input className="num" inputMode="decimal" value={v.ibscbs_sn_p_ibs ?? ""} onChange={(ev) => set({ ibscbs_sn_p_ibs: ev.target.value })} aria-label="Alíquota efetiva do IBS no Simples Nacional" />
            </Field>
            <Field label="CBS do Simples (PGDAS), %" hint="Alíquota efetiva a partir de 2027; vazio não calcula." error={e("ibscbs_sn_p_cbs")}>
              <Input className="num" inputMode="decimal" value={v.ibscbs_sn_p_cbs ?? ""} onChange={(ev) => set({ ibscbs_sn_p_cbs: ev.target.value })} aria-label="Alíquota efetiva da CBS no Simples Nacional" />
            </Field>
          </>}
          <Field label="Regime do IBS/CBS" hint={dicaRegime} error={erroRegime}>
            <Select
              value={String(regimeIBSCBS)}
              options={regimeIncompativel ? [...opcoesRegime, { value: String(regimeIBSCBS), label: `${rotuloRegime} (não se aplica a este CRT)` }] : opcoesRegime}
              onChange={(ev) => set({ ibscbs_regime: Number(ev.target.value) as CfgInput["ibscbs_regime"] })}
              aria-label="Regime do IBS/CBS"
              aria-invalid={!!erroRegime}
            />
          </Field>
          {exigeAtividade && (
            <Field label="Atividade do Simples" error={e("atividade_sn")}>
              <Select
                value={atividadeSN}
                options={ATIVIDADES_SN}
                onChange={(ev) => set({
                  atividade_sn: ev.target.value as CfgInput["atividade_sn"],
                  limpar_atividade_sn: ev.target.value === "" || undefined,
                })}
                aria-label="Atividade do Simples"
                aria-invalid={!!e("atividade_sn")}
              />
              {atividadeSN ? (
                <small className="hint">Incluído em cada item da NF-e e da NFC-e emitidas a partir de 14/12/2026.</small>
              ) : (
                <small className="fiscal-rtc-aviso">
                  <Warning aria-hidden="true" />
                  Não informado: as notas são emitidas sem o código da atividade. Solicite ao contador; lojas que apenas revendem mercadorias normalmente usam 01.
                </small>
              )}
            </Field>
          )}
        </div>
        <AjudaSimplesRTC />
        <Field label="Informações complementares" hint="Incluídas em toda NF-e emitida">
          <textarea rows={2} style={{ width: "100%" }} value={v.nfe.info_complementar} onChange={(ev) => nfe({ info_complementar: ev.target.value })} aria-label="Informações complementares da NF-e" />
        </Field>
      </section>
      <section className="fsec" {...de("nfce")}>
        <header>
          <h2>Configure a NFC-e</h2>
          <p>Nota do consumidor (modelo 65), emitida a partir de uma venda ou avulsa.</p>
        </header>
        <div className="fgrid g4">
          {amb(v.nfce.ambiente, (n) => nfce({ ambiente: n as 1 }), "NFC-e")}
          <Field label="Última NFC-e emitida" hint="Da série e do ambiente selecionados. O teste não avança a numeração de Produção.">
            <Input className="num" value={String(v.nfce.ultimo)} onChange={(ev) => nfce({ ultimo: Number(digits(ev.target.value)) })} aria-label="Última NFC-e emitida" />
          </Field>
          <Field label="Série">
            <Input className="num" value={String(v.nfce.serie)} onChange={(ev) => nfce({ serie: Number(digits(ev.target.value)) })} aria-label="Série da NFC-e" />
          </Field>
        </div>
        <QRCodeNFCe nfce={v.nfce} trava={travaQR} erros={erros} onChange={nfce} credenciais={(ambiente) => {
          const campos = ambientesQR[ambiente];
          const definido = configSalva[campos.definido];
          const opcional = versaoQR(v.nfce, ambiente, travaQR) === 3;
          const rotuloOpcional = opcional ? " · opcional na versão 3" : "";
          const erroCSC = e(campos.csc);
          return <>
            <Field label={`ID do token (CSC)${rotuloOpcional}`} hint="Até seis dígitos, gerado na SEFAZ" error={e(`nfce.${campos.token}`)}>
              <Input value={v.nfce[campos.token] ?? ""} maxLength={6} onChange={(ev) => nfce({ [campos.token]: digits(ev.target.value) })} aria-label={`ID do token de ${campos.nome}`} />
            </Field>
            <Field label={`CSC${rotuloOpcional}`} hint={definido ? (opcional ? "Há um CSC armazenado (criptografado). Mantenha-o caso possa retornar à versão 2." : "Há um CSC armazenado (criptografado). Digite apenas para alterar.") : "Código que acompanha o ID, também gerado na SEFAZ"} error={erroCSC}>
              <Input type="password" autoComplete="new-password" value={csc[ambiente]} onChange={(ev) => setCsc({ ...csc, [ambiente]: ev.target.value })}
                placeholder={definido ? "••••••••••••••••" : ""} aria-label={`CSC de ${campos.nome}`} aria-invalid={!!erroCSC} />
            </Field>
            {definido && (
              <div className="fiscal-csc-apagar">
                <button type="button" className="btn ghost" onClick={() => salvar(ambiente)} disabled={salvando}>
                  Excluir o CSC de {campos.nome}
                </button>
              </div>
            )}
          </>;
        }} />
        {emEtapas && v.nfce.ambiente === 1 && <ProducaoAviso />}
        <Field label="Informações complementares" hint="Incluídas em toda NFC-e emitida">
          <textarea rows={2} style={{ width: "100%" }} value={v.nfce.info_complementar} onChange={(ev) => nfce({ info_complementar: ev.target.value })} aria-label="Informações complementares da NFC-e" />
        </Field>
      </section>
      <section className="fsec" {...de("nfse")}>
        <header>
          <h2>Configure a NFS-e</h2>
          <p>Nota de serviços, pelo padrão nacional.</p>
        </header>
        <div className="fis-banner" style={{ marginBottom: 0 }}>
          <span>Numeração, série, ambiente, regime e inscrição municipal da NFS-e são configurados em tela própria. O certificado A1 é o mesmo desta página.</span>
          {emEtapas ? (
            <button type="button" className="btn" onClick={irNfse} data-testid="config-nfse">
              {sujo ? "Salvar e configurar a NFS-e" : "Configurar a NFS-e"}
            </button>
          ) : (
            <Link to="/fiscal/nfse/configuracoes" className="btn" data-testid="config-nfse">
              Configurar a NFS-e
            </Link>
          )}
        </div>
      </section>
      <section className="fsec" {...de("compras")}>
        <header>
          <h2>Notas de compras na SEFAZ</h2>
          <p>As notas emitidas contra o CNPJ da loja são recebidas automaticamente em Notas de compras.</p>
        </header>
        <div className="cfg-row">
          <div>
            <b>Consultar automaticamente</b>
            <small>O sistema consulta a SEFAZ de tempos em tempos (no máximo uma vez por hora) quando a loja tem certificado A1 válido. Você ainda pode consultar imediatamente em Notas de compras.</small>
          </div>
          <Switch checked={v.consulta_automatica !== false} onChange={(x) => set({ consulta_automatica: x })} label="Consultar automaticamente as notas de compras" />
        </div>
        <div className="cfg-row">
          <div>
            <b>Manifestar ciência automaticamente</b>
            <small>
              Quando a nota é recebida apenas em resumo, a consulta automática envia à SEFAZ a «ciência da operação» (no máximo 20 por rodada) para liberar o XML completo. Nunca confirma nem desconhece. Atenção: a ciência é um ato fiscal em nome da loja e não pode ser desfeita. Desativado por padrão.
            </small>
          </div>
          <Switch checked={v.ciencia_automatica === true} onChange={(x) => set({ ciencia_automatica: x })} label="Manifestar ciência automaticamente" />
        </div>
      </section>
      <section className="fsec" {...de("compras")}>
        <header>
          <h2>SPED EFD ICMS/IPI</h2>
          <p>A escrituração fiscal que o contador gera por loja.</p>
        </header>
        <div className="cfg-row">
          <div>
            <b>EFD obrigatória</b>
            <small>
              {v.crt === 1
                ? "O Simples Nacional é dispensado da EFD ICMS/IPI (Protocolo ICMS 03/2011, cláusula segunda; RICMS-BA, art. 248): o ICMS é recolhido no DAS e o sistema não gera o arquivo. Ative apenas se a UF ou o fisco exigir a EFD da loja."
                : "Esta loja é do regime normal ou do Simples com excesso de sublimite: a EFD ICMS/IPI é sempre gerada, independentemente desta opção."}
            </small>
          </div>
          {v.crt === 1 && <Switch checked={v.efd_obrigatoria ?? false} onChange={(x) => set({ efd_obrigatoria: x })} label="EFD obrigatória nesta loja" />}
        </div>
        <div className="cfg-row">
          <div>
            <b>Apurar DIFAL e ST na EFD</b>
            <small>
              Gera no SPED o C101, o E200 (ICMS-ST) e o E300 (DIFAL e FCP do destino) a partir das notas autorizadas. O contador informa as guias por UF no portal. Antes do uso definitivo, valide no PVA um arquivo gerado com esta opção: este leiaute ainda não foi validado pelo programa oficial. Desativado por padrão; apenas um administrador pode alterar.
            </small>
          </div>
          <Switch checked={v.efd_difal_st ?? false} disabled={!can("*")} onChange={(x) => set({ efd_difal_st: x })} label="Apurar DIFAL e ST na EFD" />
        </div>
        <div className="cfg-row">
          <div>
            <b>Estoque na EFD (bloco K)</b>
            <small>
              Informa no SPED o saldo de cada produto no último dia do mês (K200). É obrigatório para atacadistas (CNAE 462 a 469), salvo dispensa da UF; o varejo, em regra, não entrega. Antes do uso definitivo, confira no programa oficial (PVA) um arquivo com o bloco K. Desativado por padrão; apenas um administrador pode alterar.
            </small>
          </div>
          <Switch checked={v.efd_bloco_k ?? false} disabled={!can("*")} onChange={(x) => set({ efd_bloco_k: x })} label="Informar o estoque (bloco K) na EFD" />
        </div>
      </section>
      <section className="fsec" {...de("compras")}>
        <header>
          <h2>Autorize o download do XML</h2>
          <p>Quem pode baixar o XML das NF-e e NFC-e no portal nacional, por exemplo o contador.</p>
        </header>
        {v.xml_autorizados.map((d, i) => (
          <div key={idsXml.chave(i)} className="addrow" style={{ marginTop: 6 }}>
            <Input value={formatDoc(d)} onChange={(ev) => set({ xml_autorizados: v.xml_autorizados.map((x, k) => (k === i ? docAlfa(ev.target.value) : x)) })} aria-label={`CPF ou CNPJ ${i + 1}`} />
            <button className="icon-btn" onClick={() => set({ xml_autorizados: idsXml.remover(v.xml_autorizados, i) })} aria-label={`Remover CPF ou CNPJ ${i + 1}`}>
              <Trash className="ic" />
            </button>
            {e(`xml_autorizados[${i}]`) && <small className="err">{e(`xml_autorizados[${i}]`)}</small>}
          </div>
        ))}
        <div className="addrow">
          <button className="btn ghost" onClick={() => set({ xml_autorizados: [...v.xml_autorizados, ""] })}>
            <Plus className="ic" />
            Adicionar CPF/CNPJ
          </button>
        </div>
      </section>
      {editavel && !emEtapas && (
        <div className="savebar solo">
          <span className="muted">Aplicam-se à loja {cfg.data.loja_nome}.</span>
          <div className="actions">
            <button className="btn ghost" onClick={() => { setErros({}); esquecerConsultas(); setV(null); }}>
              Cancelar
            </button>
            <button className="btn primary" onClick={() => salvar()} disabled={salvando} data-testid="salvar-config-fiscal">
              {salvando ? "Salvando…" : "Salvar configurações"}
            </button>
          </div>
        </div>
      )}
      {node}
    </fieldset>
  );
  if (!emEtapas) return form;
  const rotAmb = (n: number) => (n === 1 ? "Produção (valor fiscal)" : "Homologação (sem valor fiscal)");
  const pend = cfg.data.pendencias;
  const revisao = (
    <div className="asst-etapa" data-testid="revisao-fiscal">
      {jaSalvo &&
        (pend.length > 0 ? (
          <div className="asst-note warn" data-testid="fiscal-pendencias">
            <Warning />
            <div>
              <b>Salvo. Pendências para emitir notas nesta loja:</b>
              <ul>
                {pend.map((p) => (
                  <li key={p}>{p}</li>
                ))}
              </ul>
            </div>
          </div>
        ) : (
          <div className="asst-note info" data-testid="fiscal-pronto">
            <CheckCircle />
            <div>
              <b>Salvo. Nenhuma pendência para emitir.</b> NF-e em {rotAmb(cfg.data.nfe.ambiente)}; NFC-e em {rotAmb(cfg.data.nfce.ambiente)}.
            </div>
          </div>
        ))}
      {jaSalvo && can("fiscal.notas.ver") && loja !== me.data?.loja_atual.id && (
        <p className="muted" style={{ marginBottom: 16 }} data-testid="checagem-outra-loja">
          A pré-checagem da homologação aplica-se à loja ativa. Para verificar esta loja, saia do passo a passo e troque a loja no topo da tela.
        </p>
      )}
      {jaSalvo && can("fiscal.notas.ver") && loja === me.data?.loja_atual.id && (
        <div style={{ marginBottom: 16 }}>
          <button type="button" className="btn" onClick={preChecagem} disabled={checando} data-testid="verificar-checagem">
            {checando && <Spinner label="Verificando" />}
            Verificar pré-checagem
          </button>
          <small className="muted" style={{ marginLeft: 10 }}>Não emite nenhuma nota.</small>
          {erroChecagem && <p role="alert" className="note warn" style={{ marginTop: 10 }}>{erroChecagem}</p>}
          {checagem && (
            <div style={{ marginTop: 10 }}>
              <ResultadoChecagem checagem={checagem} />
            </div>
          )}
        </div>
      )}
      <Bloco titulo="Empresa" etapa="empresa" onEditar={et.irPara} linhas={[["Razão social", v.razao_social], ["CNPJ", formatDoc(v.cnpj)], ["Nome fantasia", v.fantasia], ["Inscrição estadual", v.ie], ["Inscrição municipal", v.im], ["CNAE", v.cnae], ["Regime", REGIMES.find((r) => r.value === String(v.crt))?.label]]} />
      <Bloco titulo="Endereço e contato" etapa="endereco" onEditar={et.irPara} linhas={[["Endereço", [[v.logradouro, v.numero].filter(Boolean).join(", "), v.bairro, [v.cidade, v.uf].filter(Boolean).join("/"), v.cep].filter(Boolean).join(" · ")], ["Código IBGE", v.codigo_municipio], ["Telefone", v.telefone], ["E-mail", v.email]]} />
      <Bloco titulo="Certificado digital" etapa="certificado" onEditar={et.irPara} linhas={[["Situação", cfg.data.certificado ? `${cfg.data.certificado.titular} · ${cfg.data.certificado.situacao === "valido" ? "válido" : cfg.data.certificado.situacao}` : "Não enviado"]]} />
      <Bloco titulo="NF-e" etapa="nfe" onEditar={et.irPara} linhas={[["Ambiente", rotAmb(v.nfe.ambiente)], ["Série", String(v.nfe.serie)], ["Última emitida", String(v.nfe.ultimo)], ["DANFE simplificado", v.nfe.danfe_simplificado ? "Sim" : ""], ["Regime do IBS/CBS", rotuloRegime], ["Atividade do Simples", exigeAtividade && rotuloAtividade]]} />
      <Bloco titulo="NFC-e" etapa="nfce" onEditar={et.irPara} linhas={[["Ambiente", rotAmb(v.nfce.ambiente)], ["Série", String(v.nfce.serie)], ["Última emitida", String(v.nfce.ultimo)], ...([2, 1] as const).flatMap((ambiente): [string, string][] => {
        const campos = ambientesQR[ambiente];
        return [
          [`QR Code em ${campos.nome}`, `Versão ${versaoQR(v.nfce, ambiente, travaQR)}`],
          [`ID do token de ${campos.nome}`, v.nfce[campos.token] ?? ""],
          [`CSC de ${campos.nome}`, csc[ambiente] || configSalva[campos.definido] ? "Informado" : "Não informado"],
        ];
      })]} />
      <Bloco titulo="Compras e XML" etapa="compras" onEditar={et.irPara} linhas={[["Consulta automática", v.consulta_automatica !== false ? "Ativada" : "Desativada"], ["XML autorizado a", v.xml_autorizados.map(formatDoc).join(", ")]]} />
    </div>
  );
  return (
    <Assistente
      titulo="Configurar a emissão de notas"
      et={et}
      onCompleto={onCompleto}
      descartar={{ titulo: "Sair do passo a passo?", texto: "Os dados digitados e não salvos permanecem no formulário completo, para salvar ou desfazer.", rotulo: "Sair" }}
      sujo={() => sujo}
      onFechar={() => onFechar?.()}
      aoAvancar={(de) => {
        // o CNPJ que já veio gravado só se consulta se ainda falta razão social ou endereço
        if (de.id === "empresa" && estadoCnpj.fase === "ocioso" && (!t(v.razao_social) || !t(v.logradouro))) consulta.consultar(v.cnpj);
      }}
      salvar={async () => {
        if (jaSalvo) return onFechar?.();
        await salvar();
      }}
      salvando={salvando}
      rotuloSalvar={jaSalvo ? "Concluir" : "Salvar configurações"}
      revisao={{ id: "revisao", conteudo: revisao }}
    >
      {form}
    </Assistente>
  );
}

const ProducaoAviso = () => (
  <div className="asst-note warn" data-testid="aviso-producao">
    <Warning />
    <div>
      <b>Produção: notas com valor fiscal.</b> Ao salvar, a confirmação será solicitada.
    </div>
  </div>
);

// ---------- Certificado digital ----------

export function Certificado({ lojaId, versao, aoSalvar }: { lojaId?: string; versao?: string; aoSalvar?: (atual: string) => void } = {}) {
  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  const { confirm, node } = useConfirm();
  const loja = useLojaDoFormulario(lojaId);
  const cfg = useConfigFiscal(loja);
  const [arquivo, setArquivo] = useState<File | null>(null);
  const [senha, setSenha] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState("");
  const c = cfg.data?.certificado;
  const enviar = async () => {
    if (!arquivo) return setErro("Selecione o arquivo do certificado (.pfx ou .p12).");
    setEnviando(true);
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
    } finally {
      setEnviando(false);
    }
  };
  const remover = async () => {
    if (!(await confirm("Remover o certificado?", "Após a remoção, não é mantida cópia do certificado. Será necessário enviá-lo novamente para emitir notas.", "Remover", true))) return;
    try {
      const { response } = await api.callResposta(api.client.DELETE("/fiscal/certificado", { params: { query: { loja_id: loja, versao: versao ?? cfg.data?.atualizado_em } } }));
      const atual = response.headers.get("X-Atualizado-Em");
      if (atual) aoSalvar?.(atual);
      toast("Certificado removido");
      qc.invalidateQueries({ queryKey: ["fiscal-config"] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível remover."), "erro", acaoDoConflito(e));
    }
  };
  if (!can("fiscal.certificado.ver")) return <Empty title="Sem permissão" text="Solicite ao administrador a permissão de ver o certificado digital." />;
  if (cfg.isLoading) return <Spinner />;
  if (estadoDaLista(cfg, false) === "erro") return <ErroCarregar q={cfg} oque="o certificado digital" />;
  return (
    <>
      <section className="fsec">
        <header>
          <h2>Selecione o certificado digital da empresa</h2>
          <p>O certificado assina as notas fiscais. É armazenado criptografado (AES-GCM); o arquivo e a senha nunca são exibidos.</p>
        </header>
        <div className="type-pick" style={{ gridTemplateColumns: "repeat(2, minmax(0, 1fr))", maxWidth: 620 }} role="radiogroup" aria-label="Tipo de certificado" {...radiosTeclado()}>
          <button type="button" role="radio" aria-checked>
            <ShieldCheck className="ic" />
            <b>Certificado A1</b>
            <small>Arquivo digital (.pfx), com validade de 1 ano.</small>
          </button>
          <button type="button" role="radio" aria-checked={false} disabled>
            <ShieldCheck className="ic" />
            <b>
              Certificado A3 <span className="pill-t">em breve</span>
            </b>
            <small>Dispositivo; só para nota de produto.</small>
          </button>
        </div>
      </section>
      {c && (
        <section className="fsec">
          <header>
            <h2>Situação</h2>
          </header>
          <div className="fis-cert">
            <span className={`selo ${c.situacao}`} data-testid="situacao-certificado">
              {c.situacao === "valido" ? "Válido" : c.situacao === "vencendo" ? "Vence em breve" : "Vencido"}
            </span>
            <span>
              Certificado A1 válido até <b>{dataHoraBR(c.valido_ate).slice(0, 10)}</b> ({c.dias_para_vencer} dias)
            </span>
          </div>
          <dl className="kv-l" style={{ marginTop: 12, maxWidth: 560 }}>
            <dt>Titular</dt>
            <dd>{c.titular}</dd>
            <dt>Documento</dt>
            <dd>{formatDoc(c.documento) || "—"}</dd>
            <dt>Impressão digital (SHA-1)</dt>
            <dd className="mono" style={{ wordBreak: "break-all" }}>{c.impressao}</dd>
            <dt>Enviado por</dt>
            <dd>
              {c.enviado_por || "—"} em {dataHoraBR(c.enviado_em)}
            </dd>
          </dl>
          {can("fiscal.certificado.editar") && (
            <div className="addrow">
              <button className="btn danger" onClick={remover} data-testid="remover-certificado">
                <Trash className="ic" />
                Remover certificado
              </button>
              <small className="muted">Após a remoção, não é mantida cópia do certificado.</small>
            </div>
          )}
        </section>
      )}
      {can("fiscal.certificado.editar") && (
        <section className="fsec">
          <header>
            <h2>{c ? "Substituir o certificado" : "Enviar o certificado"}</h2>
            <p>Selecione o arquivo e informe a senha. O certificado precisa ter a mesma raiz de CNPJ desta loja.</p>
          </header>
          <div className="fgrid g4">
            <Field label="Arquivo do certificado (.pfx ou .p12)" span={2}>
              <input type="file" accept=".pfx,.p12" onChange={(e) => setArquivo(e.target.files?.[0] ?? null)} aria-label="Arquivo do certificado" data-testid="arquivo-certificado" />
            </Field>
            <Field label="Senha do certificado">
              <SenhaInput autoComplete="new-password" value={senha} onChange={(e) => setSenha(e.target.value)} aria-label="Senha do certificado" data-testid="senha-certificado" />
            </Field>
          </div>
          {erro && (
            <div className="note warn" style={{ marginTop: 10 }} data-testid="erro-certificado">
              {erro}
            </div>
          )}
          <div className="addrow">
            <button className="btn primary" onClick={enviar} disabled={enviando || !arquivo} data-testid="enviar-certificado">
              <UploadSimple className="ic" />
              {enviando ? "Enviando…" : "Enviar certificado"}
            </button>
          </div>
        </section>
      )}
      {node}
    </>
  );
}

// ---------- Página ----------

type AbaAux = "naturezas" | "tributacoes" | "regras-ncm" | "intermediadores" | "transacoes" | "configuracoes" | "certificado";

export function FiscalAuxiliares() {
  const nav = useNavigate();
  // ?etapas=1 abre a configuração fiscal em etapas (assistente); ?aba= abre a aba pedida (central de configurações)
  const { etapas, aba: abaPedida } = useSearch({ strict: false }) as { etapas?: unknown; aba?: unknown };
  const emEtapas = String(etapas ?? "") === "1";
  const [aba, setAba] = useState<AbaAux>(() => {
    if (emEtapas) return "configuracoes";
    const pedida = String(abaPedida ?? "");
    return ["naturezas", "tributacoes", "regras-ncm", "intermediadores", "transacoes", "configuracoes", "certificado"].includes(pedida) ? (pedida as AbaAux) : "naturezas";
  });
  const irEtapas = (ligar: boolean) => nav({ to: "/fiscal/auxiliares" as never, search: (ligar ? { etapas: 1 } : {}) as never, replace: true });
  return (
    <>
      <div className="page-head reveal" data-m14={useModoUI() === "desktop" ? undefined : ""}>
        <div>
          <div className="eyebrow">Fiscal</div>
          <h1>Impostos e certificado</h1>
        </div>
      </div>
      <FiscalTabs />
      <Tabs
        value={aba}
        onChange={setAba}
        items={[
          { value: "naturezas", label: "Naturezas de operações" },
          { value: "tributacoes", label: "Tributações" },
          { value: "regras-ncm", label: "Regras por NCM" },
          { value: "intermediadores", label: "Intermediadores" },
          { value: "transacoes", label: "Transações de pagamento" },
          { value: "configuracoes", label: "Configurações" },
          { value: "certificado", label: "Certificado digital" },
        ]}
      />
      <div style={{ marginTop: 16 }}>
        {aba === "naturezas" && <Naturezas />}
        {aba === "tributacoes" && <Tributacoes />}
        {aba === "regras-ncm" && <RegrasNCM />}
        {aba === "intermediadores" && <Intermediadores />}
        {aba === "transacoes" && <Suspense fallback={<Spinner />}><TransacoesPagamento /></Suspense>}
        {aba === "configuracoes" && <Configuracoes emEtapas={emEtapas} onEtapas={() => irEtapas(true)} onCompleto={() => irEtapas(false)} onFechar={() => irEtapas(false)} />}
        {aba === "configuracoes" && !emEtapas && <><RecursosNFe /><ModelosEmailNota /></>}
        {aba === "certificado" && <><Certificado /><Homologacao /></>}
      </div>
    </>
  );
}
