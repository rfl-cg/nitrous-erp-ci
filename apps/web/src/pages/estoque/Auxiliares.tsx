import { msgErro, msgErroSimples } from "../../lib/erro";
import { acaoConflitoDeEdicao, acaoDoConflito } from "../../lib/versao-edicao";
import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, useEffect, useRef, useState } from "react";
import { modoToque } from "../../lib/documentos";
import { useEstadoDaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { api, useCan } from "../../lib/session";
import { Empty, Field, Input, Modal, Select, Spinner, Switch, Tabs, useToast, ThAcoes } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { CamposExtras } from "../cadastros/Auxiliares";
import { CentrosCusto } from "../comum/CentrosCusto";
import { CampoCor, CampoNome, CampoSwitch, colunaEdicao, GruposBloqueados, SituacoesAuxiliar, type ModuloSituacoes } from "../situacoes/SituacoesAuxiliar";
import { ComprasTabs, useSituacoes } from "./comum";
import { useLojas } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { digits, contagem, plural } from "../../lib/format";

const LANCA: Record<string, string> = { nao: "Não lança", estoque_financeiro: "Lança estoque e financeiro", estoque: "Lança somente estoque", financeiro: "Lança somente financeiro" };
export type AbaAuxiliarEstoque = "situacoes" | "extras" | "centros" | "perdas" | "emails" | "config";
type Aba = AbaAuxiliarEstoque;
const AuxiliaresCelular = lazy(() => import("./celular/AuxiliaresCelular"));

export function EstoqueAuxiliares() {
  return <VistaPorModo celular={<AuxiliaresCelular />} mesa={<EstoqueAuxiliaresDeMesa />} />;
}

/** A seção aberta, a mesma no computador e no celular: continua quando a vista troca (aparelho girado). */
export function useAbaAuxiliar() {
  return useEstadoDaTela<Aba>("compras-config:aba", () => {
    const a = new URLSearchParams(location.search).get("aba") as Aba;
    return ["situacoes", "extras", "centros", "perdas", "emails", "config"].includes(a) ? a : "situacoes";
  });
}

function EstoqueAuxiliaresDeMesa() {
  const [aba, setAba] = useAbaAuxiliar();
  return (
    <>
      <div className="page-head reveal" data-m14={useModoUI() === "desktop" ? undefined : ""}>
        <div>
          <div className="eyebrow">Compras</div>
          <h1>Configurações de compras</h1>
        </div>
      </div>
      <ComprasTabs />
      <Tabs
        items={[
          { value: "situacoes" as Aba, label: "Situações de compras" },
          { value: "extras" as Aba, label: "Campos extras" },
          { value: "centros" as Aba, label: "Centros de custo" },
          { value: "perdas" as Aba, label: "Motivos de perda" },
          { value: "emails" as Aba, label: "Modelos de e-mail" },
          { value: "config" as Aba, label: "Configurações" },
        ]}
        value={aba}
        onChange={setAba}
      />
      {aba === "situacoes" && <Situacoes />}
      {aba === "extras" && <CamposExtras ENT={{ compra: "Compras", cotacao: "Cotações" }} perm="estoque.auxiliares" completo texto="Aparecem no cadastro de compras e de cotações, na impressão e na busca avançada." exemplo="Ex.: Nº do pedido do fornecedor, Centro de recebimento." />}
      {aba === "centros" && (
        <CentrosCusto
          perm="estoque.auxiliares"
          cabecalho={
            <header>
              <h2>Centros de custo</h2>
              <p>Classificam as compras (ex.: Loja, Escritório, Manutenção). O Financeiro usa os mesmos.</p>
            </header>
          }
        />
      )}
      {aba === "perdas" && <MotivosPerda />}
      {aba === "emails" && <Emails />}
      {aba === "config" && <Configuracoes />}
    </>
  );
}

type SitEdit = Schemas["SituacaoCompraInput"] & { id?: string };
const situacaoParaEditor = (s: Schemas["SituacaoCompra"]): SitEdit => ({ versao: s.atualizado_em, id: s.id, nome: s.nome, cor: s.cor, padrao: s.padrao, exibir_listagem: s.exibir_listagem, lancamento: s.lancamento, permite_edicao: s.permite_edicao, grupos_bloqueados: s.grupos_bloqueados });
const novaSituacao = (): SitEdit => ({ nome: "", cor: "cinza", padrao: false, exibir_listagem: true, lancamento: "nao", permite_edicao: true, grupos_bloqueados: [] });

export function SituacoesEstoque() { return <Situacoes />; }
export function MotivosPerdaEstoque() { return <MotivosPerda />; }
export function EmailsEstoque() { return <Emails />; }
export function ConfiguracoesEstoque() { return <Configuracoes />; }

function Situacoes() {
  // erro-silencioso: o erro da lista sai no CorpoDaLista e no AvisoAtualizar de SituacoesAuxiliar (DUP-225)
  const lista = useSituacoes();
  const modulo: ModuloSituacoes<Schemas["SituacaoCompra"], SitEdit> = {
    permissao: "estoque.auxiliares",
    lista,
    chaveConsulta: ["situacoes-compra"],
    paraEditor: situacaoParaEditor,
    nova: novaSituacao,
    ordenar: (corpo) => api.call(api.client.PUT("/situacoes-compra/ordem", { body: corpo })),
    criar: (body) => api.call(api.client.POST("/situacoes-compra", { body })),
    atualizar: (id, body) => api.call(api.client.PUT("/situacoes-compra/{id}", { params: { path: { id } }, body })),
    excluir: (s) => api.call(api.client.DELETE("/situacoes-compra/{id}", { params: { path: { id: s.id } } })),
    tabelaClasse: "table-wrap",
    cabecalho: { titulo: "Situações de compras", texto: `Cada compra recebe uma situação, que pode lançar o estoque e o financeiro. ${modoToque() ? "Use «Subir» e «Descer»" : "Arraste as linhas"} para definir a ordem.`, testidNova: "nova-situacao" },
    colunas: [{ cab: "Lançamento", cel: (s) => LANCA[s.lancamento], classe: (s) => (s.lancamento === "nao" ? "muted" : "") }, colunaEdicao()],
    etiquetaPadrao: (s) => s.padrao,
    confirmarExclusao: (s) => ({ titulo: `Excluir a situação ${s.nome}?`, texto: s.em_uso ? `Há ${contagem(s.em_uso, "compra", "compras")} nela; altere a situação ${plural(s.em_uso, "dela", "delas")} antes.` : "Esta ação não pode ser desfeita." }),
    modal: { titulo: (e) => (e.id ? "Editar situação de compra" : "Nova situação de compra"), largo: true, salvar: () => "Salvar situação", testidSalvar: "salvar-situacao" },
    corpo: ({ edit, alterar, erros, grupos, podeGrupos }) => (
      <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
        <CampoNome edit={edit} alterar={alterar} erros={erros} hint="Exibição da situação na compra" />
        <CampoCor edit={edit} alterar={alterar} />
        <CampoSwitch titulo="Padrão" rotulo="Padrão (sugerida em toda compra nova)" valor={!!edit.padrao} aoMudar={(v) => alterar({ ...edit, padrao: v })} erro={erros.padrao} />
        <CampoSwitch titulo="Exibir na listagem" valor={edit.exibir_listagem !== false} aoMudar={(v) => alterar({ ...edit, exibir_listagem: v })} hint="Se não, as compras nesta situação não aparecem na lista" />
        <Field label="Lançar estoque e financeiro" req hint="Movimentações da compra nesta situação">
          <Select value={edit.lancamento} onChange={(e) => alterar({ ...edit, lancamento: e.target.value as never })} options={Object.entries(LANCA).map(([value, label]) => ({ value, label }))} aria-label="Lançar estoque e financeiro" />
        </Field>
        <CampoSwitch titulo="Permite edição" valor={edit.permite_edicao !== false} aoMudar={(v) => alterar({ ...edit, permite_edicao: v })} hint="Se não, a compra fica bloqueada nesta situação" />
        <Field como="grupo" label="Bloquear grupos de usuários" span={2} hint="Integrantes desses grupos não alteram a situação de uma compra que estiver nela. Opcional.">
          {podeGrupos ? <GruposBloqueados edit={edit} alterar={alterar} grupos={grupos} /> : <small className="muted">Só quem gerencia grupos de acesso pode selecionar.</small>}
        </Field>
      </div>
    ),
  };
  return <SituacoesAuxiliar m={modulo} />;
}

function MotivosPerda() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const lista = useQuery({ queryKey: ["motivos-perda-estoque"], queryFn: () => api.call(api.client.GET("/motivos-perda-estoque")) });
  const [nome, setNome] = useState("");
  const inv = () => qc.invalidateQueries({ queryKey: ["motivos-perda-estoque"] });
  const add = async () => {
    try {
      await api.call(api.client.POST("/motivos-perda-estoque", { body: { nome } }));
      setNome("");
      inv();
    } catch (e) {
      toast(msgErro(e, "Não foi possível salvar."), "erro");
    }
  };
  return (
    <div className="fsec">
      <header>
        <h2>Motivos de perda</h2>
        <p>Motivo da baixa do produto no estoque: quebra, vencimento, furto, amostra, uso interno. Selecionados em Ajustes, no registro de uma saída.</p>
      </header>
      {can("estoque.auxiliares.criar") && (
        <form className="addrow" style={{ marginTop: 0, marginBottom: 12 }} onSubmit={(e) => (e.preventDefault(), nome.trim() && add())}>
          <input className="mini" style={{ width: 280, height: 34 }} value={nome} onChange={(e) => setNome(e.target.value)} placeholder="Novo motivo" aria-label="Novo motivo de perda" />
          <button className="btn" disabled={!nome.trim()}>
            <Plus className="ic" />
            Adicionar
          </button>
        </form>
      )}
      {estadoDaLista(lista, false) === "erro" ? (
        <ErroCarregar q={lista} oque="os motivos de perda" />
      ) : (lista.data ?? []).length === 0 ? (
        <Empty title="Nenhum motivo de perda" />
      ) : (
        <table aria-label="Motivos de perda">
          <tbody>
            {lista.data?.map((m) => (
              <tr key={m.id}>
                <td>
                  {m.nome} {m.em_uso > 0 && <span className="pill-t">{contagem(m.em_uso, "perda", "perdas")}</span>}
                </td>
                <td className="r">
                  {can("estoque.auxiliares.excluir") && (
                    <button
                      className="icon-btn rm"
                      aria-label={`Excluir ${m.nome}`}
                      onClick={async () => {
                        try {
                          await api.call(api.client.DELETE("/motivos-perda-estoque/{id}", { params: { path: { id: m.id } } }));
                          inv();
                        } catch (e) {
                          toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
                        }
                      }}
                    >
                      <Trash className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

function Emails() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const lista = useQuery({ queryKey: ["modelos-email"], queryFn: () => api.call(api.client.GET("/modelos-email")) });
  const [edit, setEdit] = useState<Schemas["ModeloEmail"] | null>(null);
  const salvar = async () => {
    if (!edit) return;
    try {
      await api.call(api.client.PUT("/modelos-email/{modelo}", { params: { path: { modelo: edit.modelo as "cotacao" } }, body: { assunto: edit.assunto, corpo: edit.corpo, versao: edit.atualizado_em } }));
      qc.invalidateQueries({ queryKey: ["modelos-email"] });
      toast("Modelo salvo");
      setEdit(null);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível salvar."), "erro", acaoDoConflito(e));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  return (
    <div className="fsec">
      <header>
        <h2>Modelos de e-mail</h2>
        <p>Personalize os e-mails de cotação e de compra com os dados da sua empresa.</p>
      </header>
      {estadoDaLista(lista, false) === "erro" && <ErroCarregar q={lista} oque="os modelos de e-mail" />}
      <TabelaResponsiva rotulo="Modelos de e-mail" semEnvoltorioDesktop><table>
        <thead>
          <tr>
            <th>Modelo</th>
            <th>Assunto</th>
            <ThAcoes />
          </tr>
        </thead>
        <tbody>
          {lista.data?.map((m) => (
            <tr key={m.modelo}>
              <td>{m.modelo === "cotacao" ? "Cotação" : "Compra"}</td>
              <td className="mono">{m.assunto}</td>
              <td className="r">
                {can("estoque.auxiliares.editar") && (
                  <button className="icon-btn" aria-label={`Editar modelo ${m.modelo}`} onClick={() => setEdit(m)}>
                    <PencilSimple className="ic" />
                  </button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table></TabelaResponsiva>
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        wide
        title={`Modelo de e-mail: ${edit?.modelo === "cotacao" ? "Cotação" : "Compra"}`}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado}>
              Salvar modelo
            </button>
          </>
        }
      >
        {edit && (
          <>
            <Field label="Assunto">
              <Input value={edit.assunto} onChange={(e) => setEdit({ ...edit, assunto: e.target.value })} />
            </Field>
            <Field label="Mensagem" hint="Variáveis: [codigo], [data], [valor_total], [fornecedor], [empresa], [link], [prazo]">
              <textarea rows={10} value={edit.corpo} onChange={(e) => setEdit({ ...edit, corpo: e.target.value })} />
            </Field>
          </>
        )}
      </Modal>
    </div>
  );
}

const COLUNAS: [string, string, string][] = [
  ["numero_item", "Número do item", "Em todos os documentos"],
  ["codigo", "Código do produto", "Em todos os documentos"],
  ["unidade", "Unidade", "Em todos os documentos"],
  ["imagem", "Imagem do produto", "Em todos os documentos"],
  ["descricao", "Descrição do produto", "Compra"],
  ["ncm", "NCM", "Compra"],
  ["valor_unitario", "Valor unitário", "Compra"],
  ["subtotal", "Subtotal", "Compra"],
];

function Configuracoes() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const cfg = useQuery({ queryKey: ["estoque-config"], queryFn: () => api.call(api.client.GET("/estoque/configuracoes")) });
  const [c, setC] = useState<Schemas["Config"] | null>(null);
  const [n, setN] = useState<Schemas["Numeracao"] | null>(null);
  const [alterado, setAlterado] = useState(false);
  const [erros, setErros] = useState<Record<string, string>>({});
  const numeroAlterado = (base: Schemas["Numeracao"] | undefined): boolean => !!n && !!base && (n.cotacoes !== base.cotacoes || n.compras !== base.compras || n.ajustes !== base.ajustes || n.transferencias !== base.transferencias);
  const lojasDaEmpresa = useLojas();
  const num = useQuery({ refetchOnWindowFocus: (query) => !numeroAlterado(query.state.data), queryKey: ["numeracao"], queryFn: () => api.call(api.client.GET("/estoque/numeracao")) });
  useEffect(() => { if (cfg.data && !alterado) setC(cfg.data); }, [cfg.data, alterado]);
  useEffect(() => num.data && setN(num.data), [num.data]);
  // ROB-85: o hook fica acima dos `return` antecipados; `salvar` (que precisa de `c` e `n` já carregados) entra no ref abaixo
  const salvarRef = useRef<() => Promise<void>>(async () => {});
  const { executar, ocupado } = useAcaoUnica(() => salvarRef.current());
  // sem isto a falha deixava o Spinner girando para sempre
  if (!c && estadoDaLista(cfg, false) === "erro") return <ErroCarregar q={cfg} oque="as configurações" />;
  if (!n && estadoDaLista(num, false) === "erro") return <ErroCarregar q={num} oque="a numeração" />;
  if (!c || !n) return <Spinner />;
  const edita = can("estoque.auxiliares.editar");
  const set = <K extends keyof Schemas["Config"]>(k: K, v: Schemas["Config"][K]) => { setAlterado(true); setC({ ...c, [k]: v }); };
  // Os dois modos pelo código do produto são um refinamento de «código no fornecedor», num campo à parte (seguro numa volta de versão).
  const vincularPor = (v: string) => {
    const peloCodigo = v === "codigo" || v === "codigo_nome";
    setAlterado(true);
    setC({ ...c, xml_vincular: (peloCodigo ? "codigo_fornecedor" : v) as Schemas["Config"]["xml_vincular"], xml_vincular_codigo: (peloCodigo ? v : "") as Schemas["Config"]["xml_vincular_codigo"] });
  };
  const sw = (k: keyof Schemas["Config"], titulo: string, txt: string) => (
    <div className="cfg-row">
      <div>
        <b>{titulo}</b>
        <small>{txt}</small>
      </div>
      <Switch checked={!!c[k]} onChange={(v) => set(k, v as never)} label={titulo} />
    </div>
  );
  const sel = (k: keyof Schemas["Config"], titulo: string, txt: string, ops: Record<string, string>, padrao?: string) => (
    <div className="cfg-row">
      <div>
        <b>{titulo}</b>
        <small>{txt}</small>
      </div>
      <select value={String(c[k] || padrao || c[k])} onChange={(e) => set(k, e.target.value as never)} aria-label={titulo}>
        {Object.entries(ops).map(([v, l]) => (
          <option key={v} value={v}>
            {l}
          </option>
        ))}
      </select>
    </div>
  );
  const salvar = async () => {
    setErros({});
    try {
      if (numeroAlterado(num.data)) {
        const atual = await api.call(api.client.PUT("/estoque/numeracao", { body: { ...n, atualizado_em: undefined, versao: n.atualizado_em } }));
        qc.setQueryData(["numeracao"], atual);
      }
      const { atualizado_em: versao, ...config } = c;
      const salvo = await api.call(api.client.PUT("/estoque/configuracoes", { body: { ...config, versao } }));
      setC(salvo);
      qc.setQueryData(["estoque-config"], salvo);
      setAlterado(false);
      qc.invalidateQueries({ queryKey: ["estoque-config"] });
      qc.invalidateQueries({ queryKey: ["numeracao"] });
      qc.invalidateQueries({ queryKey: ["config-gerais"] }); // a chave «Localização de estoque» chega às telas por aqui
      toast("Configurações salvas");
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e, async () => {
          await Promise.all([cfg.refetch(), num.refetch()]);
          setAlterado(false);
          setErros({});
        });
        if (acao) {
          toast(e.message, "erro", acao);
          return;
        }
      }
      if (e instanceof ApiError) setErros(e.fields);
      toast(msgErro(e, "Não foi possível salvar."), "erro");
    }
  };
  salvarRef.current = salvar;
  return (
    <div className="form-body" style={{ maxWidth: 980 }}>
      <ErroApoio consultas={[[lojasDaEmpresa, OQUE.lojas]]} />
      <section className="fsec">
        <header>
          <h2>Regras de estoque</h2>
          <p>Aplicam-se a compras e vendas.</p>
        </header>
        {sel("custo_compra", "Valor de custo nas compras", "Atualização do custo do produto pela compra", { nao_atualizar: "Não atualizar", ultimo: "Usar o custo da última compra", medio: "Usar o custo médio" })}
        {sw("transferencia_transito", "Transferência em dois passos", "A saída deixa a mercadoria «em trânsito» e a loja de destino confere e registra a entrada ao receber. Desativado: a transferência é instantânea")}
        {sel("compra_ratear", "Ratear frete e impostos no custo", "O frete e os impostos somados ao total da compra entram no custo de cada produto, por valor ou por peso", { nao: "Não ratear", valor: "Ratear pelo valor dos itens", peso: "Ratear pelo peso dos itens" })}
        {sw("estoque_negativo", "Permitir estoque negativo", "Vendas, ajustes e transferências mesmo sem saldo")}
      </section>
      <section className="fsec">
        <header>
          <h2>Recebimento da compra</h2>
          <p>Conferência cega: quem recebe informa o que contou, sem ver a quantidade do pedido. As divergências aparecem só depois de confirmar a contagem, e o estoque entra só no fim.</p>
        </header>
        <div className="cfg-row">
          <div>
            <b>Tolerância de recebimento (%)</b>
            <small>Excedente aceito sobre o pedido em cada item. 0 (padrão): não excede o pedido. Ex.: com 2 %, são aceitas até 102 de 100</small>
          </div>
          <input
            className="cell num"
            style={{ width: 110, textAlign: "right", fontSize: 16 }}
            inputMode="decimal"
            value={c.tolerancia_recebimento_pct ?? ""}
            placeholder="0"
            onChange={(e) => set("tolerancia_recebimento_pct", e.target.value)}
            aria-label="Tolerância de recebimento em percentual"
            aria-invalid={!!erros.tolerancia_recebimento_pct}
            title={erros.tolerancia_recebimento_pct}
            disabled={!edita}
          />
        </div>
        {(lojasDaEmpresa.data ?? []).map((l) => {
          const ligada = (c.conferencia_cega_lojas ?? []).includes(l.id);
          return (
            <div className="cfg-row" key={l.id}>
              <div>
                <b>Conferência cega · {l.nome}</b>
                <small>Desativada por padrão: o recebimento exibe o pedido</small>
              </div>
              <Switch checked={ligada} onChange={(v) => set("conferencia_cega_lojas", v ? [...(c.conferencia_cega_lojas ?? []), l.id] : (c.conferencia_cega_lojas ?? []).filter((x) => x !== l.id))} label={`Conferência cega da loja ${l.nome}`} />
            </div>
          );
        })}
      </section>
      <section className="fsec">
        <header>
          <h2>Reserva de estoque</h2>
          <p>Com a reserva ativada, o orçamento aprovado e a venda ainda sem baixa reservam o saldo: Disponível = saldo − reservas. A reserva é liberada ao baixar, perder, cancelar, expirar, editar ou excluir. Reservar além do saldo apenas gera um aviso.</p>
        </header>
        {(lojasDaEmpresa.data ?? []).map((l) => {
          const ligada = (c.reserva_lojas ?? []).includes(l.id);
          return (
            <div className="cfg-row" key={l.id}>
              <div>
                <b>Reservar estoque · {l.nome}</b>
                <small>Desativada por padrão: o disponível é sempre o saldo</small>
              </div>
              <Switch checked={ligada} onChange={(v) => set("reserva_lojas", v ? [...(c.reserva_lojas ?? []), l.id] : (c.reserva_lojas ?? []).filter((x) => x !== l.id))} label={`Reservar estoque da loja ${l.nome}`} />
            </div>
          );
        })}
      </section>
      <section className="fsec">
        <header>
          <h2>Lote e localização</h2>
          <p>Rastreio por lote nas entradas e saídas, e endereço do produto no estoque.</p>
        </header>
        {sw("controle_lote", "Controle de lote", "Produtos com lote exigem o lote nas compras, vendas e ajustes")}
        {sel("selecao_lote_vendas", "Seleção de lote nas vendas", "Lote sugerido ao lançar o produto numa venda", { primeiro_vencer: "Selecionar primeiro a vencer", manual: "Selecionar manualmente" })}
        {sw("localizacao", "Localização de estoque", "Campo de localização no produto, na etiqueta e no relatório")}
      </section>
      <section className="fsec">
        <header>
          <h2>Avisos de cotações</h2>
          <p>Forma de aviso quando um fornecedor responde.</p>
        </header>
        {sel("aviso_cotacao", "Cotações respondidas", "Aviso quando o fornecedor devolve a cotação", { sistema_email: "No sistema e por e-mail", sistema: "Só no sistema", nao: "Não avisar" })}
      </section>
      <section className="fsec">
        <header>
          <h2>Último número de cada registro</h2>
          <p>Aplica-se apenas à loja atual. O próximo documento usa o número seguinte.</p>
        </header>
        <TabelaResponsiva rotulo="Último número de cada registro" semEnvoltorioDesktop><table className="itab linhas-cartoes">
          <thead>
            <tr>
              <th>Registro</th>
              <th className="r">Último número usado</th>
              <th className="r">Próximo número</th>
            </tr>
          </thead>
          <tbody>
            {(
              [
                ["cotacoes", "Cotações", "Número de cada cotação a fornecedores"],
                ["compras", "Compras", "Número de cada compra lançada"],
                ["ajustes", "Ajustes de estoque", "Número de cada ajuste manual de estoque"],
                ["transferencias", "Transferências de estoque", "Número de cada transferência entre lojas"],
              ] as const
            ).map(([k, l, t]) => (
              <tr key={k}>
                <td className="nome" data-label="Registro">
                  <b>{l}</b>
                  <small>{t}</small>
                </td>
                <td className="r" data-label="Último número usado">
                  <input className={`cell num ${erros[k] ? "invalid" : ""}`} value={n[k]} onChange={(e) => setN({ ...n, [k]: Number(digits(e.target.value)) || 0 })} aria-label={`Último número de ${l}`} />
                  {erros[k] && <small className="err">{erros[k]}</small>}
                </td>
                <td className="r" data-label="Próximo número">
                  <span className="pill-t">Próximo · {n[k] + 1}</span>
                </td>
              </tr>
            ))}
          </tbody>
        </table></TabelaResponsiva>
      </section>
      <section className="fsec">
        <header>
          <h2>Textos padrão</h2>
          <p>Incluídos automaticamente em cada documento novo; podem ser alterados no próprio documento.</p>
        </header>
        <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
          <Field label="Compras" hint="Observações de toda compra nova">
            <textarea rows={3} value={c.texto_compras} onChange={(e) => set("texto_compras", e.target.value)} placeholder="Sem texto padrão" />
          </Field>
          <Field label="Cotações" hint="Observações de toda cotação enviada ao fornecedor">
            <textarea rows={3} value={c.texto_cotacoes} onChange={(e) => set("texto_cotacoes", e.target.value)} placeholder="Sem texto padrão" />
          </Field>
        </div>
      </section>
      <section className="fsec">
        <header>
          <h2>Informações exibidas nos documentos</h2>
          <p>Colunas impressas em compras e cotações.</p>
        </header>
        {COLUNAS.map(([k, l, onde]) => (
          <div className="cfg-row" key={k}>
            <div>
              <b>{l}</b>
              <small>{onde}</small>
            </div>
            <Switch checked={c.doc_colunas.includes(k)} onChange={(v) => set("doc_colunas", v ? [...c.doc_colunas, k] : c.doc_colunas.filter((x) => x !== k))} label={l} />
          </div>
        ))}
      </section>
      <section className="fsec">
        <header>
          <h2>Importação do XML na compra</h2>
          <p>Como os valores da nota do fornecedor entram no custo de cada produto.</p>
        </header>
        {sw("xml_frete", "Considerar frete", "Soma o frete da nota no custo do produto")}
        {sw("xml_desconto", "Considerar desconto", "Abate o desconto da nota no custo do produto")}
        {sw("xml_impostos", "Considerar impostos", "Soma ICMS-ST, IPI, seguro e II no custo do produto")}
        {sw("xml_outras", "Considerar outras despesas", "Soma as outras despesas da nota no custo do produto")}
        <div className="cfg-row">
          <div>
            <b>Vincular produtos por</b>
            <small>Forma de localizar o item da nota no cadastro. Pelo código, prevalece o registrado para o fornecedor; em caso de ambiguidade, o item fica sem vínculo.</small>
          </div>
          <select value={c.xml_vincular_codigo || c.xml_vincular} onChange={(e) => vincularPor(e.target.value)} aria-label="Vincular produtos por">
            <option value="nome">Nome do produto</option>
            <option value="ean">Código de barras (EAN)</option>
            <option value="codigo_fornecedor">Código do produto no fornecedor</option>
            <option value="codigo">Código do produto</option>
            <option value="codigo_nome">Código e nome</option>
          </select>
        </div>
        {sel("conferencia_nota_por", "Conferir a nota pela quantidade", "Ao importar, a nota é comparada com o pedido de compra do fornecedor. Apenas avisa: a importação não é bloqueada", { pedida: "Pedida", recebida: "Recebida" }, "pedida")}
      </section>
      {edita && (
        <div className="savebar" style={{ marginLeft: 0 }}>
          <span className="muted">As alterações aplicam-se aos próximos documentos</span>
          <div className="actions">
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-config">
              Salvar configurações
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
