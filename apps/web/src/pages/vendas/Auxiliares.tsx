import { msgErro, msgErroSimples, errosDeCampos, temErrosDeCampo } from "../../lib/erro";
import { acaoConflitoDeEdicao, useEditorVersionado } from "../../lib/versao-edicao";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { Eye, PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { Field, Input, InputInteiro, Modal, Select, Spinner, Switch, Tabs, useConfirm, useToast, ThAcoes, Textarea } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista, type ConsultaComErro } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { CidadeInput } from "../../ui/CidadeInput";
import { brl, digits, maskCEP, plural } from "../../lib/format";
import { CamposExtras } from "../cadastros/Auxiliares";
import { CampoCor, CampoNome, CampoSwitch, colunaEdicao, GruposBloqueados, SituacoesAuxiliar, type ModuloSituacoes } from "../situacoes/SituacoesAuxiliar";
import { MetasAba } from "./Metas";
import { ModelosPedido } from "./Modelos";
import { useCanais, useMotivosPerda, useSituacoesPedido, VendasTabs, type Etapa } from "./comum";
import { ativosOuAtual, useFormas, useFuncionarios, useLojas } from "../../lib/listas-apoio";
import { useIrParaErro } from "../../lib/ir-para-erro";

type Aba = "situacoes" | "modelos" | "canais" | "veiculos" | "motivos" | "formas" | "frete" | "extras" | "mensagens" | "config" | "metas";
const P = "vendas.auxiliares";

/** Fontes de impressão da referência (6 a 15 px); o valor já gravado continua na lista, mesmo fora dela. */
const fontes = (atual: number) => [...new Set([6, 7, 8, 9, 10, 11, 12, 13, 14, 15, atual])].sort((a, b) => a - b);

export function VendasAuxiliares() {
  const can = useCan();
  // MENU-62: a aba vem do endereço, porque o menu tem «Metas» e «Configurações de vendas» no mesmo caminho: escolher um com o outro
  // aberto precisa trocar a aba (e o submenu acende o certo)
  const nav = useNavigate();
  const aba = useRouterState({ select: (s) => (s.location.search as { aba?: Aba }).aba }) || (can("vendas.auxiliares.ver") || !can("vendas.metas.ver") ? "situacoes" : "metas");
  const setAba = (v: Aba) => void nav({ to: "/vendas/auxiliares", search: { aba: v } as never, replace: true, resetScroll: false });
  // no celular a aba de metas é uma tela própria; ela fica no mesmo lugar da árvore nas duas larguras, para não perder o que foi escolhido
  const soMetas = useModoUI() === "celular" && aba === "metas";
  return (
    <>
      {!soMetas && (
        <>
        <div className="page-head reveal">
          <div>
            <div className="eyebrow">Vendas</div>
            <h1>Configurações de vendas</h1>
          </div>
        </div>
        <VendasTabs />
        <Tabs
          items={[
            { value: "situacoes" as Aba, label: "Situações" },
            { value: "modelos" as Aba, label: "Modelos" },
            { value: "canais" as Aba, label: "Canais" },
            { value: "motivos" as Aba, label: "Motivos de perda" },
            { value: "formas" as Aba, label: "Formas de pagamento" },
            { value: "frete" as Aba, label: "Frete próprio" },
            ...(can("vendas.entregas.ver") ? [{ value: "veiculos" as Aba, label: "Veículos de entrega" }] : []),
            { value: "extras" as Aba, label: "Campos extras" },
            { value: "mensagens" as Aba, label: "Mensagens" },
            { value: "config" as Aba, label: "Configurações" },
            ...(can("vendas.metas.ver") ? [{ value: "metas" as Aba, label: "Metas" }] : []),
          ]}
          value={aba}
          onChange={setAba}
        />
        {aba === "situacoes" && <Situacoes />}
        {aba === "modelos" && <ModelosPedido />}
        {aba === "canais" && <Canais />}
        {aba === "motivos" && <MotivosPerda />}
        {aba === "formas" && <Formas />}
        {aba === "frete" && <FretePropria />}
        {aba === "veiculos" && <VeiculosEntrega />}
        {aba === "extras" && <CamposExtras ENT={{ orcamento: "Orçamentos", venda: "Vendas" }} perm={P} completo texto="Aparecem no cadastro do orçamento ou da venda, na impressão e como filtro na busca avançada." exemplo="Ex.: Nº do pedido do cliente, Bairro, Responsável pela compra." />}
        {aba === "mensagens" && <Mensagens />}
        {aba === "config" && <Configuracoes />}
        </>
      )}
      {aba === "metas" && <MetasAba />}
    </>
  );
}

// ---------------- Situações ----------------

type SitEdit = Schemas["SituacaoPedidoInput"] & { id?: string };
const situacaoParaEditor = (s: Schemas["SituacaoPedido"]): SitEdit => ({ versao: s.atualizado_em, id: s.id, nome: s.nome, cor: s.cor, padrao: s.padrao, permite_edicao: s.permite_edicao, exibir_listagem: s.exibir_listagem, exibir_link: s.exibir_link, lanca_estoque: s.lanca_estoque, lanca_financeiro: s.lanca_financeiro, nota_produto: s.nota_produto, nota_servico: s.nota_servico, enviar_mensagem: s.enviar_mensagem, assinatura: s.assinatura, cancela: s.cancela, grupos_bloqueados: s.grupos_bloqueados, mensagem_id: s.mensagem_id ?? undefined, sugere_venda_id: s.sugere_venda_id ?? undefined });
const NOTA: Record<string, string> = { nao: "Não gerar", gerar: "Gerar sem emitir", emitir: "Gerar e emitir" };
const novaSituacao = (): SitEdit => ({ nome: "", cor: "cinza", padrao: false, permite_edicao: true, exibir_listagem: true, exibir_link: true, lanca_estoque: false, lanca_financeiro: false, nota_produto: "nao", nota_servico: "nao", enviar_mensagem: false, assinatura: false, grupos_bloqueados: [] });

function Situacoes() {
  const [etapa, setEtapa] = useState<Etapa>("orcamento");
  // erro-silencioso: o erro da lista sai no CorpoDaLista e no AvisoAtualizar de SituacoesAuxiliar (DUP-225)
  const lista = useSituacoesPedido(etapa);
  const vendas = useSituacoesPedido("venda");
  const mensagens = useQuery({ queryKey: ["mensagens-venda"], queryFn: () => api.call(api.client.GET("/mensagens-venda")) });
  const venda = etapa === "venda";
  const modulo: ModuloSituacoes<Schemas["SituacaoPedido"], SitEdit> = {
    permissao: P,
    lista,
    chaveConsulta: ["situacoes-pedido", etapa],
    chaveInvalidar: ["situacoes-pedido"],
    paraEditor: situacaoParaEditor,
    nova: novaSituacao,
    ordenar: (corpo) => api.call(api.client.PUT("/situacoes-pedido/{etapa}/ordem", { params: { path: { etapa } }, body: corpo })),
    criar: (body) => api.call(api.client.POST("/situacoes-pedido/{etapa}", { params: { path: { etapa } }, body })),
    atualizar: (id, body) => api.call(api.client.PUT("/situacoes-pedido/{etapa}/{id}", { params: { path: { etapa, id } }, body })),
    excluir: (s) => api.call(api.client.DELETE("/situacoes-pedido/{etapa}/{id}", { params: { path: { etapa, id: s.id } } })),
    cabecalho: {
      titulo: `Situações ${venda ? "da venda" : "do orçamento"}`,
      texto: `${venda ? "Cada venda recebe uma situação, que pode baixar o estoque, lançar o financeiro, gerar nota e enviar mensagem." : "Cada orçamento recebe uma situação, que pode disparar automações como mensagem e sugerir gerar a venda."} Arraste as linhas para definir a ordem.`,
      testidNova: "nova-situacao",
    },
    acima: <Tabs items={[{ value: "orcamento" as Etapa, label: "De orçamento" }, { value: "venda" as Etapa, label: "De venda" }]} value={etapa} onChange={setEtapa} />,
    colunas: venda
      ? [
          { cab: "Estoque e financeiro", cel: (s) => (s.lanca_estoque && s.lanca_financeiro ? "Lança estoque e financeiro" : s.lanca_estoque ? "Lança estoque" : s.lanca_financeiro ? "Lança financeiro" : "Não lança"), classe: (s) => (!s.lanca_estoque && !s.lanca_financeiro ? "muted" : "") },
          colunaEdicao(),
        ]
      : [{ cab: "Gera venda", cel: (s) => (s.sugere_venda_id ? `Sugere: ${vendas.data?.find((v) => v.id === s.sugere_venda_id)?.nome ?? "venda"}` : "Não sugere"), classe: (s) => (s.sugere_venda_id ? "" : "muted") }],
    tabelaClasse: "table-wrap",
    classeOrdem: "situacao-ordem",
    etiquetaPadrao: (s) => s.padrao,
    confirmarExclusao: (s) => ({ titulo: `Excluir a situação ${s.nome}?`, texto: s.em_uso ? `${plural(s.em_uso, "Há 1 documento nela; altere a situação dele", `Há ${s.em_uso} documentos nela; altere a situação deles`)} antes.` : "Esta ação não pode ser desfeita." }),
    modal: { titulo: (e) => `${e.id ? "Editar" : "Nova"} situação ${venda ? "de venda" : "de orçamento"}`, largo: true, salvar: () => "Salvar situação", testidSalvar: "salvar-situacao" },
    corpo: ({ edit, alterar, erros, grupos, podeGrupos }) => {
      const sw = (k: keyof SitEdit, titulo: string, hint?: string) => <CampoSwitch titulo={titulo} valor={!!edit[k]} aoMudar={(v) => alterar({ ...edit, [k]: v })} hint={hint} />;
      return (
        <>
          <h3 style={{ fontSize: 13, margin: "0 0 10px" }}>Situação</h3>
          <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
            <CampoNome edit={edit} alterar={alterar} erros={erros} hint="Exibição no documento e nas listas" />
            <CampoCor edit={edit} alterar={alterar} />
            {venda && sw("padrao", "Situação padrão", "Sugerida em toda venda nova")}
            {!venda && sw("padrao", "Situação padrão", "Sugerida em todo orçamento novo")}
            {venda && sw("permite_edicao", "Permite edição", "Se não, a venda nesta situação fica bloqueada")}
            {sw("exibir_listagem", "Exibir na listagem", "Se não, os documentos nesta situação não aparecem na lista")}
            {sw("reserva_estoque", "Reserva o estoque", venda ? "A venda nesta situação, ainda sem baixa, reserva o saldo nas lojas com a reserva ativada" : "O orçamento nesta situação (aprovado) reserva o saldo nas lojas com a reserva ativada")}
            {venda && sw("exibir_link", "Exibir no link de cobrança", "Se não, a situação não aparece na página do cliente")}
            {erros.padrao && <small className="err">{erros.padrao}</small>}
          </div>
          <h3 style={{ fontSize: 13, margin: "16px 0 10px" }}>Automações · ações executadas automaticamente quando o documento recebe esta situação</h3>
          <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
            {venda ? (
              <>
                <Field label="Estoque" hint="Baixa o estoque ao receber esta situação">
                  <Select value={edit.lanca_estoque ? "sim" : "nao"} onChange={(e) => alterar({ ...edit, lanca_estoque: e.target.value === "sim" })} options={[{ value: "nao", label: "Não lançar estoque" }, { value: "sim", label: "Lançar estoque" }]} aria-label="Estoque" />
                </Field>
                <Field label="Financeiro" hint="Lança as parcelas em contas a receber">
                  <Select value={edit.lanca_financeiro ? "sim" : "nao"} onChange={(e) => alterar({ ...edit, lanca_financeiro: e.target.value === "sim" })} options={[{ value: "nao", label: "Não lançar financeiro" }, { value: "sim", label: "Lançar financeiro" }]} aria-label="Financeiro" />
                </Field>
                <Field label="Nota de produto" hint="NF-e dos produtos da venda">
                  <Select value={edit.nota_produto ?? "nao"} onChange={(e) => alterar({ ...edit, nota_produto: e.target.value as never })} options={Object.entries(NOTA).map(([value, label]) => ({ value, label: `${label} NF-e` }))} aria-label="Nota de produto" />
                </Field>
                <Field label="Nota de serviço" hint="NFS-e dos serviços da venda: gera o rascunho ou já emite">
                  <Select value={edit.nota_servico ?? "nao"} onChange={(e) => alterar({ ...edit, nota_servico: e.target.value as never })} options={Object.entries(NOTA).map(([value, label]) => ({ value, label: `${label} NFS-e` }))} aria-label="Nota de serviço" />
                </Field>
              </>
            ) : (
              <Field label="Converter em venda" hint="Situação sugerida ao gerar a venda">
                <Select value={edit.sugere_venda_id ?? ""} onChange={(e) => alterar({ ...edit, sugere_venda_id: e.target.value || undefined })} placeholder="Não sugerir gerar venda" options={(vendas.data ?? []).map((v) => ({ value: v.id, label: `Sugerir venda em ${v.nome}` }))} aria-label="Converter em venda" />
                <ErroOpcoes q={vendas} oque="as situações de venda" />
              </Field>
            )}
            <Field label="Envio de mensagem" hint="Envia ao cliente por e-mail (SMS e WhatsApp automáticos dependem de provedor)">
              <Select
                value={edit.enviar_mensagem ? (edit.mensagem_id ?? "padrao") : "nao"}
                onChange={(e) => alterar({ ...edit, enviar_mensagem: e.target.value !== "nao", mensagem_id: e.target.value === "nao" || e.target.value === "padrao" ? undefined : e.target.value })}
                options={[{ value: "nao", label: "Não enviar" }, { value: "padrao", label: "Enviar a mensagem padrão" }, ...(mensagens.data ?? []).filter((m) => m.modelo === etapa).map((m) => ({ value: m.id, label: `Enviar: ${m.assunto}` }))]}
                aria-label="Envio de mensagem"
              />
              <ErroOpcoes q={mensagens} oque="as mensagens" />
            </Field>
            {sw("assinatura", "Assinatura digital", "Oferece o aceite no link do cliente")}
            {sw("cancela", venda ? "Cancela a venda (devolve estoque, cupom e reserva)" : "Cancela o orçamento (não pode mais ser assinado)", "Marca esta situação como a de cancelamento, mesmo que o nome seja alterado")}
          </div>
          <h3 style={{ fontSize: 13, margin: "16px 0 10px" }}>Bloqueie grupos de usuários nesta situação</h3>
          {podeGrupos ? <GruposBloqueados edit={edit} alterar={alterar} grupos={grupos} /> : <small className="muted">Só quem gerencia grupos de acesso pode selecionar.</small>}
          <small className="hint" style={{ display: "block", marginTop: 6 }}>
            Integrantes desses grupos não podem alterar a situação de um documento que estiver nela.
          </small>
        </>
      );
    },
  };
  return <SituacoesAuxiliar m={modulo} />;
}

// ---------------- Canais e formas (lista simples) ----------------

function ListaSimples<T extends { id: string; nome: string }>({
  titulo,
  novoRotulo,
  texto,
  itens,
  consulta,
  colunas,
  novo,
  salvarItem,
  excluirItem,
  form,
}: {
  titulo: string;
  novoRotulo: string;
  texto: string;
  itens: T[];
  /** a consulta da lista: carregando, erro (com «Tentar de novo») e o aviso quando a atualização falha */
  consulta: ConsultaComErro;
  colunas: (t: T) => React.ReactNode;
  novo: () => Partial<T>;
  salvarItem: (t: Partial<T>) => Promise<void>;
  excluirItem: (t: T) => Promise<void>;
  form: (t: Partial<T>, set: (t: Partial<T>) => void, erros: Record<string, string>) => React.ReactNode;
}) {
  const can = useCan();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const { edit, setEdit, alterar } = useEditorVersionado<Partial<T>, T>(itens, (registro) => registro);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro();
  const salvar = async () => {
    if (!edit) return;
    setErros({});
    try {
      await salvarItem(edit);
      toast("Salvo");
      setEdit(null);
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) toast(e.message, "erro", acao);
        else {
          setErros(errosDeCampos(e, "nome"));
          irParaErro();
        }
      } else toast(msgErro(e, "Não foi possível salvar."), "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  return (
    <div className="fsec">
      <header>
        <h2>{titulo}</h2>
        <p>{texto}</p>
        {can(`${P}.criar`) && (
          <button className="btn hbtn" onClick={() => setEdit(novo())}>
            <Plus className="ic" />
            {novoRotulo}
          </button>
        )}
      </header>
      <AvisoAtualizar q={consulta} />
      <CorpoDaLista
        q={consulta}
        oque={`a lista de ${titulo.toLowerCase()}`}
      >
        <TabelaResponsiva rotulo={titulo} semEnvoltorioDesktop className="table-wrap"><table>
          <tbody>
            {itens.map((t) => (
              <tr key={t.id}>
                {colunas(t)}
                <td className="r">
                  {can(`${P}.editar`) && (
                    <button className="icon-btn" aria-label={`Editar ${t.nome}`} onClick={() => setEdit(t)}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                  {can(`${P}.excluir`) && (
                    <button
                      className="icon-btn rm"
                      aria-label={`Excluir ${t.nome}`}
                      onClick={async () => {
                        if (!(await confirm(`Excluir ${t.nome}?`, "Esta ação não pode ser desfeita.", "Excluir", true))) return;
                        try {
                          await excluirItem(t);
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
        </table></TabelaResponsiva>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        title={titulo}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado}>
              Salvar
            </button>
          </>
        }
      >
        {edit && form(edit, alterar, erros)}
      </Modal>
      {node}
    </div>
  );
}

function Canais() {
  const qc = useQueryClient();
  const l = useCanais();
  const inv = () => qc.invalidateQueries({ queryKey: ["canais-venda"] });
  return (
    <ListaSimples<Schemas["CanalVenda"]>
      titulo="Canais de venda"
      novoRotulo="Novo canal de venda"
      texto="Origem da venda: loja física, site, telefone, marketplace. Aplica-se a orçamentos e vendas."
      itens={l.data ?? []}
      consulta={l}
      colunas={(c) => (
        <td>
          {c.nome}
          {c.padrao && <span className="pill-t">Padrão</span>}
        </td>
      )}
      novo={() => ({ nome: "", padrao: false })}
      salvarItem={async (c) => {
        const body = { versao: c.atualizado_em, nome: c.nome ?? "", padrao: !!c.padrao };
        if (c.id) await api.call(api.client.PUT("/canais-venda/{id}", { params: { path: { id: c.id } }, body }));
        else await api.call(api.client.POST("/canais-venda", { body }));
        inv();
      }}
      excluirItem={async (c) => {
        await api.call(api.client.DELETE("/canais-venda/{id}", { params: { path: { id: c.id } } }));
        inv();
      }}
      form={(c, set, erros) => (
        <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
          <Field label="Nome" req error={erros.nome} hint="Ex.: Loja física, Site">
            <Input autoFocus value={c.nome ?? ""} onChange={(e) => set({ ...c, nome: e.target.value })} aria-label="Nome do canal" />
          </Field>
          <div className="f">
            <span>Definir como padrão</span>
            <Switch checked={!!c.padrao} onChange={(v) => set({ ...c, padrao: v })} label="Definir como padrão" />
            <small className="hint">Selecionado por padrão em cada novo cadastro</small>
          </div>
        </div>
      )}
    />
  );
}

function MotivosPerda() {
  const qc = useQueryClient();
  const l = useMotivosPerda();
  const inv = () => qc.invalidateQueries({ queryKey: ["motivos-perda"] });
  return (
    <ListaSimples<Schemas["MotivoPerda"]>
      titulo="Motivos de perda"
      novoRotulo="Novo motivo de perda"
      texto="Motivo de um orçamento não ser convertido em venda: preço, concorrente, prazo. Solicitado ao mover o orçamento para uma situação de perda ou cancelamento e exibido no relatório de orçamentos."
      itens={l.data ?? []}
      consulta={l}
      colunas={(m) => (
        <td>
          {m.nome}
          {m.em_uso > 0 && <span className="pill-t">{m.em_uso} {plural(m.em_uso, "orçamento", "orçamentos")}</span>}
        </td>
      )}
      novo={() => ({ nome: "" })}
      salvarItem={async (m) => {
        const body = { versao: m.atualizado_em, nome: m.nome ?? "" };
        if (m.id) await api.call(api.client.PUT("/motivos-perda/{id}", { params: { path: { id: m.id } }, body }));
        else await api.call(api.client.POST("/motivos-perda", { body }));
        inv();
      }}
      excluirItem={async (m) => {
        await api.call(api.client.DELETE("/motivos-perda/{id}", { params: { path: { id: m.id } } }));
        inv();
      }}
      form={(m, set, erros) => (
        <Field label="Motivo" req error={erros.nome} hint="Ex.: Preço, Concorrente, Prazo de entrega">
          <Input autoFocus value={m.nome ?? ""} onChange={(e) => set({ ...m, nome: e.target.value })} aria-label="Nome do motivo" />
        </Field>
      )}
    />
  );
}

const TIPOS_FORMA: Record<string, string> = { dinheiro: "Dinheiro", pix: "Pix", cartao_credito: "Cartão de crédito", cartao_debito: "Cartão de débito", boleto: "Boleto", transferencia: "Transferência", cheque: "Cheque", vale: "Vale-compra", outro: "Outro" };

function Formas() {
  const qc = useQueryClient();
  const l = useFormas();
  const inv = () => qc.invalidateQueries({ queryKey: ["formas-pagamento"] });
  return (
    <ListaSimples<Schemas["FormaPagamento"]>
      titulo="Formas de pagamento"
      novoRotulo="Nova forma de pagamento"
      texto="Usadas nas parcelas de orçamentos e vendas. Taxas, contas e prazos de recebimento ficam em Financeiro › Contas, plano e categorias."
      itens={l.data ?? []}
      consulta={l}
      colunas={(f) => (
        <>
          <td>{f.nome}</td>
          <td className="muted">{TIPOS_FORMA[f.tipo]}</td>
          <td>{f.ativo ? "Ativa" : <span className="muted">Inativa</span>}</td>
        </>
      )}
      novo={() => ({ nome: "", tipo: "outro", ativo: true })}
      salvarItem={async (f) => {
        const body = { versao: f.atualizado_em, nome: f.nome ?? "", tipo: (f.tipo ?? "outro") as "outro", ativo: f.ativo !== false };
        if (f.id) await api.call(api.client.PUT("/formas-pagamento/{id}", { params: { path: { id: f.id } }, body }));
        else await api.call(api.client.POST("/formas-pagamento", { body }));
        inv();
      }}
      excluirItem={async (f) => {
        await api.call(api.client.DELETE("/formas-pagamento/{id}", { params: { path: { id: f.id } } }));
        inv();
      }}
      form={(f, set, erros) => (
        <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
          <Field label="Nome" req error={erros.nome}>
            <Input autoFocus value={f.nome ?? ""} onChange={(e) => set({ ...f, nome: e.target.value })} aria-label="Nome da forma" />
          </Field>
          <Field label="Tipo">
            <Select value={f.tipo ?? "outro"} onChange={(e) => set({ ...f, tipo: e.target.value as never })} options={Object.entries(TIPOS_FORMA).map(([value, label]) => ({ value, label }))} aria-label="Tipo" />
          </Field>
          <div className="f">
            <span>Ativa</span>
            <Switch checked={f.ativo !== false} onChange={(v) => set({ ...f, ativo: v })} label="Ativa" />
          </div>
        </div>
      )}
    />
  );
}

// ---------------- Frete próprio (FRT-02) ----------------

const TIPOS_FRETE: Record<string, string> = { cep: "Faixa de CEP", cidade: "Cidade", bairro: "Bairro" };
type RegraEdit = Partial<Schemas["RegraFrete"]>;

function FretePropria() {
  const qc = useQueryClient();
  const lojas = useLojas();
  const l = useQuery({ queryKey: ["frete-regras"], queryFn: () => api.call(api.client.GET("/frete-regras")), staleTime: 60_000 });
  const inv = () => qc.invalidateQueries({ queryKey: ["frete-regras"] });
  const destino = (r: Schemas["RegraFrete"]) => (r.tipo === "cep" ? `${maskCEP(r.cep_de ?? "")} a ${maskCEP(r.cep_ate ?? "")}` : r.tipo === "bairro" ? `${r.bairro} · ${r.cidade_nome ?? ""}` : (r.cidade_nome ?? ""));
  return (
    <ListaSimples<Schemas["RegraFrete"]>
      titulo="Frete próprio"
      novoRotulo="Nova regra de frete"
      texto="Entrega da própria loja, por regra: faixa de CEP, cidade ou bairro, com limite de peso, valor fixo, frete grátis acima de um valor e prazo. Prevalece a regra mais específica (bairro, depois a menor faixa de CEP, depois a cidade); em caso de empate, a de menor ordem. Aparece na cotação da venda como «Entrega própria»."
      itens={l.data ?? []}
      consulta={l}
      colunas={(r) => (
        <>
          <td>
            {r.nome}
            {!r.ativo && <span className="pill-t">Inativa</span>}
            <small className="muted" style={{ display: "block" }}>{TIPOS_FRETE[r.tipo]} · {destino(r)}{r.peso_ate ? ` · até ${r.peso_ate} kg` : ""}{r.loja_id ? ` · ${lojas.data?.find((x) => x.id === r.loja_id)?.nome ?? "loja"}` : ""}</small>
          </td>
          <td className="num">{brl(r.valor)}{r.gratis_acima && <small className="muted" style={{ display: "block" }}>grátis acima de {brl(r.gratis_acima)}</small>}</td>
        </>
      )}
      novo={() => ({ nome: "", tipo: "cep", valor: "", ativo: true })}
      salvarItem={async (r) => {
        const body = {
          versao: r.atualizado_em, nome: r.nome ?? "", tipo: (r.tipo ?? "cep") as "cep", loja_id: r.loja_id || undefined, valor: r.valor ?? "", ativo: r.ativo !== false,
          cep_de: r.tipo === "cep" ? digits(r.cep_de ?? "") : undefined, cep_ate: r.tipo === "cep" ? digits(r.cep_ate ?? "") : undefined,
          cidade_ibge: r.tipo !== "cep" ? r.cidade_ibge || undefined : undefined, bairro: r.tipo === "bairro" ? r.bairro : undefined,
          peso_ate: r.peso_ate || undefined, gratis_acima: r.gratis_acima || undefined, prazo_dias: Number(r.prazo_dias) || 0, ordem: Number(r.ordem) || 0,
        };
        if (r.id) await api.call(api.client.PUT("/frete-regras/{id}", { params: { path: { id: r.id } }, body }));
        else await api.call(api.client.POST("/frete-regras", { body }));
        inv();
      }}
      excluirItem={async (r) => {
        await api.call(api.client.DELETE("/frete-regras/{id}", { params: { path: { id: r.id } } }));
        inv();
      }}
      form={(r: RegraEdit, set, erros) => (
        <div className="fgrid frete-regra-form" style={{ gridTemplateColumns: "1fr 1fr" }}>
          <Field label="Nome" req error={erros.nome}>
            <Input autoFocus value={r.nome ?? ""} onChange={(e) => set({ ...r, nome: e.target.value })} aria-label="Nome da regra" />
          </Field>
          <Field label="Vale para" error={erros.tipo}>
            <Select value={r.tipo ?? "cep"} onChange={(e) => set({ ...r, tipo: e.target.value as never })} options={Object.entries(TIPOS_FRETE).map(([value, label]) => ({ value, label }))} aria-label="Tipo da regra" />
          </Field>
          {r.tipo === "cep" || !r.tipo ? (
            <>
              <Field label="CEP inicial" req error={erros.cep_de}>
                <Input kind="cep" value={maskCEP(r.cep_de ?? "")} onChange={(e) => set({ ...r, cep_de: digits(e.target.value) })} aria-label="CEP inicial" />
              </Field>
              <Field label="CEP final" req error={erros.cep_ate}>
                <Input kind="cep" value={maskCEP(r.cep_ate ?? "")} onChange={(e) => set({ ...r, cep_ate: digits(e.target.value) })} aria-label="CEP final" />
              </Field>
            </>
          ) : (
            <>
              <Field label="Cidade" req error={erros.cidade_ibge} hint="Digite e selecione na lista">
                <CidadeInput value={r.cidade_nome ?? ""} aoTexto={(v) => set({ ...r, cidade_nome: v, cidade_ibge: "" })} aoEscolher={(m) => set({ ...r, cidade_nome: m.nome, cidade_ibge: m.codigo })} aria-label="Cidade" />
              </Field>
              {r.tipo === "bairro" && (
                <Field label="Bairro" req error={erros.bairro}>
                  <Input value={r.bairro ?? ""} onChange={(e) => set({ ...r, bairro: e.target.value })} aria-label="Bairro" />
                </Field>
              )}
            </>
          )}
          <Field label="Valor do frete (R$)" req error={erros.valor}>
            <Input className="num" inputMode="decimal" value={r.valor ?? ""} onChange={(e) => set({ ...r, valor: e.target.value })} aria-label="Valor do frete" />
          </Field>
          <Field label="Grátis acima de (R$)" error={erros.gratis_acima} hint="Vazio = sem frete grátis">
            <Input className="num" inputMode="decimal" value={r.gratis_acima ?? ""} onChange={(e) => set({ ...r, gratis_acima: e.target.value })} aria-label="Grátis acima de" />
          </Field>
          <Field label="Peso máximo (kg)" error={erros.peso_ate} hint="Vazio = qualquer peso">
            <Input className="num" inputMode="decimal" value={r.peso_ate ?? ""} onChange={(e) => set({ ...r, peso_ate: e.target.value })} aria-label="Peso máximo" />
          </Field>
          <Field label="Prazo (dias úteis)" error={erros.prazo_dias}>
            <Input className="num" inputMode="numeric" value={r.prazo_dias ?? ""} onChange={(e) => set({ ...r, prazo_dias: Number(digits(e.target.value)) || 0 })} aria-label="Prazo em dias úteis" />
          </Field>
          <Field label="Loja de origem" error={erros.loja_id}>
            <Select value={r.loja_id ?? ""} onChange={(e) => set({ ...r, loja_id: e.target.value || undefined })} placeholder="Todas as lojas" options={(lojas.data ?? []).map((x) => ({ value: x.id, label: x.nome }))} aria-label="Loja de origem" />
            <ErroOpcoes q={lojas} oque={OQUE.lojas} />
          </Field>
          <Field label="Ordem" error={erros.ordem} hint="Em caso de empate, prevalece a menor">
            <Input className="num" inputMode="numeric" value={r.ordem ?? ""} onChange={(e) => set({ ...r, ordem: Number(digits(e.target.value)) || 0 })} aria-label="Ordem" />
          </Field>
          <div className="f">
            <span>Ativa</span>
            <Switch checked={r.ativo !== false} onChange={(v) => set({ ...r, ativo: v })} label="Ativa" />
          </div>
        </div>
      )}
    />
  );
}

// ---------------- Veículos de entrega (ENT-02) ----------------

type VeiculoLinha = Schemas["VeiculoEntrega"] & { nome: string };

/** Veículos de entrega: o cadastro único também usado pelo MDF-e (seção «Dados fiscais»). */
export function VeiculosEntrega() {
  const qc = useQueryClient();
  const l = useQuery({ queryKey: ["/entregas/veiculos"], queryFn: () => api.call(api.client.GET("/entregas/veiculos")) });
  const funcs = useFuncionarios();
  const inv = () => qc.invalidateQueries({ queryKey: ["/entregas/veiculos"] });
  const itens: VeiculoLinha[] = (l.data?.items ?? []).map((v) => ({ ...v, nome: v.placa }));
  return (
    <ListaSimples<VeiculoLinha>
      titulo="Veículos de entrega"
      novoRotulo="Novo veículo"
      texto="Os veículos que levam as cargas. Em Entregas › Montar cargas do dia, cada veículo ativo recebe uma carga sugerida, já com o entregador padrão dele."
      itens={itens}
      consulta={l}
      colunas={(v) => (
        <>
          <td><b>{v.placa}</b>{v.descricao ? ` · ${v.descricao}` : ""}</td>
          <td className="muted">{v.entregador_nome || "Sem entregador padrão"}</td>
          <td>{v.ativo ? "Ativo" : <span className="muted">Inativo</span>}</td>
        </>
      )}
      novo={() => ({ nome: "", placa: "", descricao: "", ativo: true })}
      salvarItem={async (v) => {
        const body = {
          placa: v.placa ?? "", descricao: v.descricao ?? "", entregador_id: v.entregador_id || undefined, ativo: v.ativo !== false,
          uf: v.uf ?? "", renavam: v.renavam ?? "", rntrc: v.rntrc ?? "", tara_kg: Number(v.tara_kg) || 0, capacidade_kg: Number(v.capacidade_kg) || 0,
          tipo_rodado: (v.tipo_rodado || "05") as "05", tipo_carroceria: (v.tipo_carroceria || "02") as "02", reboque: !!v.reboque,
        };
        if (v.id) await api.call(api.client.PUT("/entregas/veiculos/{id}", { params: { path: { id: v.id } }, body }));
        else await api.call(api.client.POST("/entregas/veiculos", { body }));
        inv();
      }}
      excluirItem={async (v) => {
        await api.call(api.client.DELETE("/entregas/veiculos/{id}", { params: { path: { id: v.id } } }));
        inv();
      }}
      form={(v, set, erros) => (
        <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
          <Field label="Placa" req error={erros.placa} hint="Ex.: ABC1D23">
            <Input autoFocus value={v.placa ?? ""} maxLength={8} onChange={(e) => set({ ...v, placa: e.target.value.toUpperCase() })} aria-label="Placa" />
          </Field>
          <Field label="Descrição" error={erros.descricao} hint="Ex.: Fiorino branca, Moto 150">
            <Input value={v.descricao ?? ""} maxLength={120} onChange={(e) => set({ ...v, descricao: e.target.value })} aria-label="Descrição do veículo" />
          </Field>
          <Field label="Entregador padrão" error={erros.entregador_id}>
            <Select value={v.entregador_id ?? ""} onChange={(e) => set({ ...v, entregador_id: e.target.value || undefined })} options={[{ value: "", label: "Nenhum" }, ...ativosOuAtual(funcs.data?.items, v.entregador_id).map((f) => ({ value: f.id, label: f.nome }))]} aria-label="Entregador padrão" />
            <ErroOpcoes q={funcs} oque="os entregadores" />
          </Field>
          <div className="f">
            <span>Ativo</span>
            <Switch checked={v.ativo !== false} onChange={(a) => set({ ...v, ativo: a })} label="Ativo" />
            <small className="hint">Apenas os veículos ativos entram nas cargas do dia</small>
          </div>
          <details className="s2 veiculo-fiscal" style={{ gridColumn: "1 / -1" }} open={!!(v.tara_kg || v.rntrc || v.renavam)} data-testid="veiculo-dados-fiscais">
            <summary>Dados fiscais (MDF-e)</summary>
            <p className="muted" style={{ margin: "6px 0 10px" }}>Necessário apenas para emitir o manifesto da carga (Fiscal › MDF-e). Tara e capacidade são obrigatórias na emissão.</p>
            <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
              <Field label="UF do licenciamento" error={erros.uf}>
                <Input value={v.uf ?? ""} maxLength={2} onChange={(e) => set({ ...v, uf: e.target.value.toUpperCase() })} aria-label="UF do veículo" />
              </Field>
              <Field label="RENAVAM" error={erros.renavam} hint="De 9 a 11 dígitos">
                <Input value={v.renavam ?? ""} inputMode="numeric" maxLength={11} onChange={(e) => set({ ...v, renavam: digits(e.target.value) })} aria-label="RENAVAM" />
              </Field>
              <Field label="Tara (kg)" error={erros.tara_kg}>
                <Input value={v.tara_kg ? String(v.tara_kg) : ""} inputMode="numeric" onChange={(e) => set({ ...v, tara_kg: Number(digits(e.target.value)) || 0 })} aria-label="Tara em kg" data-testid="veiculo-tara" />
              </Field>
              <Field label="Capacidade (kg)" error={erros.capacidade_kg}>
                <Input value={v.capacidade_kg ? String(v.capacidade_kg) : ""} inputMode="numeric" onChange={(e) => set({ ...v, capacidade_kg: Number(digits(e.target.value)) || 0 })} aria-label="Capacidade em kg" data-testid="veiculo-capacidade" />
              </Field>
              <Field label="Tipo de rodado">
                <Select value={v.tipo_rodado || "05"} onChange={(e) => set({ ...v, tipo_rodado: e.target.value as "05" })} options={[{ value: "01", label: "Truck" }, { value: "02", label: "Toco" }, { value: "03", label: "Cavalo mecânico" }, { value: "04", label: "Van" }, { value: "05", label: "Utilitário" }, { value: "06", label: "Outros" }]} aria-label="Tipo de rodado" />
              </Field>
              <Field label="Carroceria">
                <Select value={v.tipo_carroceria || "02"} onChange={(e) => set({ ...v, tipo_carroceria: e.target.value as "02" })} options={[{ value: "00", label: "Não aplicável" }, { value: "01", label: "Aberta" }, { value: "02", label: "Fechada / baú" }, { value: "03", label: "Graneleira" }, { value: "04", label: "Porta-contêiner" }, { value: "05", label: "Sider" }]} aria-label="Carroceria" />
              </Field>
              <Field label="RNTRC" error={erros.rntrc} hint="Opcional para carga própria">
                <Input value={v.rntrc ?? ""} inputMode="numeric" maxLength={8} onChange={(e) => set({ ...v, rntrc: digits(e.target.value) })} aria-label="RNTRC" />
              </Field>
              <div className="f">
                <span>Reboque</span>
                <Switch checked={!!v.reboque} onChange={(a) => set({ ...v, reboque: a })} label="Reboque" />
                <small className="hint">Incluído no MDF-e apenas como reboque, sem tração</small>
              </div>
            </div>
          </details>
        </div>
      )}
    />
  );
}

// ---------------- Mensagens ----------------

const TAGS = ["[nome_cliente]", "[data]", "[valor_total]", "[codigo]", "[nome_empresa]", "[situacao]", "[vendedor]", "[link]"];
const exemplo: Record<string, string> = { "[nome_cliente]": "Mercado Serra", "[data]": "08/11/2026", "[valor_total]": "304,20", "[codigo]": "1813", "[nome_empresa]": "Sua empresa", "[situacao]": "Concretizado", "[vendedor]": "Paulo", "[link]": "https://…/p/abc123" };
const previa = (t: string) => TAGS.reduce((s, k) => s.replaceAll(k, exemplo[k]), t);

function Mensagens() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const l = useQuery({ queryKey: ["mensagens-venda"], queryFn: () => api.call(api.client.GET("/mensagens-venda")) });
  const wa = useQuery({ queryKey: ["texto-whatsapp"], queryFn: () => api.call(api.client.GET("/mensagens-venda/whatsapp")) });
  const [edit, setEdit] = useState<(Schemas["MensagemVendaInput"] & { id?: string }) | null>(null);
  const [ver, setVer] = useState(false);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro();
  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const { id, ...body } = edit;
    try {
      if (id) await api.call(api.client.PUT("/mensagens-venda/{id}", { params: { path: { id } }, body }));
      else await api.call(api.client.POST("/mensagens-venda", { body }));
      qc.invalidateQueries({ queryKey: ["mensagens-venda"] });
      toast("Mensagem salva");
      setEdit(null);
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) toast(e.message, "erro", acao);
        else {
          setErros(errosDeCampos(e, "assunto"));
          irParaErro();
        }
      } else toast(msgErro(e, "Não foi possível salvar."), "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  return (
    <div className="fsec">
      <header>
        <h2>Mensagens</h2>
        <p>Personalize as mensagens enviadas aos clientes em cada situação do orçamento ou da venda.</p>
        {can(`${P}.criar`) && (
          <button className="btn hbtn" onClick={() => setEdit({ modelo: "venda", assunto: "", corpo_email: "Olá, [nome_cliente].\nSegue a venda realizada em [data]. Em caso de dúvida, estamos à disposição.\n\n[link]", corpo_sms: "", padrao: false })}>
            <Plus className="ic" />
            Nova mensagem
          </button>
        )}
      </header>
      <AvisoAtualizar q={l} />
      <CorpoDaLista
        q={l}
        oque="as mensagens"
      >
        <TabelaResponsiva rotulo="Mensagens" semEnvoltorioDesktop className="table-wrap"><table>
          <thead>
            <tr>
              <th>Assunto</th>
              <th>Modelo</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {(l.data ?? []).map((m) => (
              <tr key={m.id}>
                <td>
                  {m.assunto}
                  {m.padrao && <span className="pill-t">Padrão</span>}
                </td>
                <td>{m.modelo === "venda" ? "Venda" : "Orçamento"}</td>
                <td className="r">
                  {can(`${P}.editar`) && (
                    <button className="icon-btn" aria-label={`Editar ${m.assunto}`} onClick={() => setEdit({ id: m.id, modelo: m.modelo, assunto: m.assunto, corpo_email: m.corpo_email, corpo_sms: m.corpo_sms, padrao: m.padrao, versao: m.atualizado_em })}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                  {can(`${P}.excluir`) && !m.padrao && (
                    <button
                      className="icon-btn rm"
                      aria-label={`Excluir ${m.assunto}`}
                      onClick={async () => {
                        if (!(await confirm(`Excluir a mensagem "${m.assunto}"?`, "Esta ação não pode ser desfeita.", "Excluir", true))) return;
                        try {
                          await api.call(api.client.DELETE("/mensagens-venda/{id}", { params: { path: { id: m.id } } }));
                          qc.invalidateQueries({ queryKey: ["mensagens-venda"] });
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
        </table></TabelaResponsiva>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        wide
        title={edit?.id ? "Editar mensagem" : "Nova mensagem"}
        footer={
          <>
            <button className="btn ghost" onClick={() => setVer(!ver)}>
              <Eye className="ic" />
              {ver ? "Editar" : "Pré-visualização"}
            </button>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado}>
              {edit?.id ? "Atualizar" : "Cadastrar"}
            </button>
          </>
        }
      >
        {edit && (
          <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
            <Field label="Assunto do e-mail" req error={erros.assunto} hint="Até 80 caracteres; texto exibido na caixa de entrada do cliente">
              <Input value={edit.assunto} maxLength={80} onChange={(e) => setEdit({ ...edit, assunto: e.target.value })} aria-label="Assunto" />
            </Field>
            <Field label="Modelo">
              <Select value={edit.modelo} onChange={(e) => setEdit({ ...edit, modelo: e.target.value as "venda" })} options={[{ value: "orcamento", label: "Orçamento" }, { value: "venda", label: "Venda" }]} aria-label="Modelo" />
            </Field>
            <div className="f">
              <span>Mensagem padrão</span>
              <Switch checked={!!edit.padrao} onChange={(v) => setEdit({ ...edit, padrao: v })} label="Mensagem padrão" />
              <small className="hint">Usada quando a situação não define uma</small>
            </div>
            <div />
            <Field label="Mensagem via e-mail" req span={2} error={erros.corpo_email}>
              {ver ? <pre className="note" style={{ whiteSpace: "pre-wrap", display: "block" }}>{previa(edit.corpo_email)}</pre> : <Textarea rows={6} value={edit.corpo_email} onChange={(e) => setEdit({ ...edit, corpo_email: e.target.value })} aria-label="Mensagem via e-mail" />}
            </Field>
            <Field label="Mensagem via SMS" hint={`${(edit.corpo_sms ?? "").length} de 120 caracteres`} error={erros.corpo_sms}>
              {ver ? <pre className="note" style={{ whiteSpace: "pre-wrap", display: "block" }}>{previa(edit.corpo_sms ?? "")}</pre> : <Textarea rows={4} maxLength={120} value={edit.corpo_sms ?? ""} onChange={(e) => setEdit({ ...edit, corpo_sms: e.target.value })} aria-label="Mensagem via SMS" />}
            </Field>
            <Field label="Mensagem via WhatsApp" hint="Conteúdo gerado automaticamente; não é editável">
              <textarea rows={4} value={ver ? previa(wa.data?.texto ?? "") : (wa.data?.texto ?? "")} readOnly aria-label="Mensagem via WhatsApp" />
              <ErroOpcoes q={wa} oque="o texto do WhatsApp" />
            </Field>
            <small className="muted" style={{ gridColumn: "1 / -1" }}>
              Tags de personalização: {TAGS.join(" ")}
            </small>
          </div>
        )}
      </Modal>
      {node}
    </div>
  );
}

// ---------------- Configurações ----------------

const COLS: [string, string, string][] = [
  ["numero_item", "Número do item", "Produtos"],
  ["codigo", "Código do produto", "Produtos"],
  ["unidade", "Unidade", "Produtos"],
  ["imagem", "Imagem do produto", "Produtos"],
  ["descricao", "Descrição do produto", "Produtos"],
  ["ncm", "NCM", "Produtos"],
  ["valor_unitario", "Valor unitário", "Produtos"],
  ["subtotal", "Subtotal", "Produtos"],
  ["descricao_servico", "Descrição do serviço", "Serviços"],
  ["imagem_servico", "Imagem do serviço", "Serviços"],
  ["anexos", "Anexos do pedido", "Anexos"],
  ["imagem_anexo", "Imagem do anexo", "Anexos"],
];

// ASS-01: lembrete automático do link de assinatura (desligado por padrão); tem o próprio salvar, separado do resto da configuração.
function LembreteAssinatura({ edita }: { edita: boolean }) {
  const toast = useToast();
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["vendas-lembrete-assinatura"], queryFn: () => api.call(api.client.GET("/vendas/assinaturas/lembrete")) });
  const [l, setL] = useState<Schemas["LembreteAssinatura"] | null>(null);
  useEffect(() => q.data && setL(q.data), [q.data]);
  const salvarRef = useRef<() => Promise<void>>(async () => {});
  const { executar, ocupado } = useAcaoUnica(() => salvarRef.current());
  if (!l) return q.isError ? <ErroCarregar q={q} oque="o lembrete de assinatura" /> : null;
  salvarRef.current = async () => {
    try {
      const r = await api.call(api.client.PUT("/vendas/assinaturas/lembrete", { body: l }));
      qc.setQueryData(["vendas-lembrete-assinatura"], r);
      toast("Lembrete de assinatura salvo");
    } catch (e) {
      toast(msgErro(e, "Não foi possível salvar."), "erro");
    }
  };
  const mudou = !!q.data && (l.ativo !== q.data.ativo || l.dias !== q.data.dias || l.maximo !== q.data.maximo);
  return (
    <section className="fsec" data-testid="lembrete-assinatura">
      <header>
        <h2>Lembrete de assinatura</h2>
        <p>Reenvia o link ao cliente que ainda não assinou. Aplica-se apenas a documentos já enviados por «Gerar e-Assinaturas».</p>
      </header>
      <div className="cfg-row">
        <div>
          <b>Lembrar automaticamente</b>
          <small>Desativado por padrão</small>
        </div>
        <Switch checked={l.ativo} onChange={(v) => edita && setL({ ...l, ativo: v })} label="Lembrar automaticamente" />
      </div>
      <div className="fgrid g4">
        <Field label="Depois de quantos dias" hint="Contados do último envio">
          <InputInteiro min={1} max={60} vazio={1} value={l.dias} onChange={(n) => setL({ ...l, dias: n ?? 1 })} aria-label="Dias para o lembrete" disabled={!edita} />
        </Field>
        <Field label="No máximo" hint="Lembretes por documento">
          <InputInteiro min={1} max={5} vazio={1} value={l.maximo} onChange={(n) => setL({ ...l, maximo: n ?? 1 })} aria-label="Máximo de lembretes" disabled={!edita} />
        </Field>
      </div>
      {edita && (
        <div style={{ display: "flex", justifyContent: "flex-end", marginTop: 10 }}>
          <button className="btn" onClick={executar} disabled={!mudou || ocupado} data-testid="salvar-lembrete-assinatura">
            Salvar lembrete
          </button>
        </div>
      )}
    </section>
  );
}

function Configuracoes() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const cfg = useQuery({ queryKey: ["vendas-config"], queryFn: () => api.call(api.client.GET("/vendas-config")) });
  const [c, setC] = useState<Schemas["ConfigVendas"] | null>(null);
  const [n, setN] = useState<Schemas["NumeracaoVendas"] | null>(null);
  const [alterado, setAlterado] = useState(false);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro();
  const [doc, setDoc] = useState<"colunas_orcamento" | "colunas_venda">("colunas_orcamento");
  const numeroAlterado = (base: Schemas["NumeracaoVendas"] | undefined): boolean => !!n && !!base && (n.orcamentos !== base.orcamentos || n.vendas !== base.vendas);
  const num = useQuery({ refetchOnWindowFocus: (query) => !numeroAlterado(query.state.data), queryKey: ["vendas-numeracao"], queryFn: () => api.call(api.client.GET("/vendas-numeracao")) });
  useEffect(() => { if (cfg.data && !alterado) setC(cfg.data); }, [cfg.data, alterado]);
  useEffect(() => num.data && setN(num.data), [num.data]);
  // ROB-85: o hook fica acima dos `return` antecipados; `salvar` (que precisa de `c` e `n` já carregados) entra no ref abaixo
  const salvarRef = useRef<() => Promise<void>>(async () => {});
  const { executar, ocupado } = useAcaoUnica(() => salvarRef.current());
  // sem isto a falha deixava o Spinner girando para sempre
  if (!c && estadoDaLista(cfg, false) === "erro") return <ErroCarregar q={cfg} oque="as configurações" />;
  if (!n && estadoDaLista(num, false) === "erro") return <ErroCarregar q={num} oque="a numeração" />;
  if (!c || !n) return <Spinner />;
  const edita = can(`${P}.editar`);
  const set = <K extends keyof Schemas["ConfigVendas"]>(k: K, v: Schemas["ConfigVendas"][K]) => { setAlterado(true); setC({ ...c, [k]: v }); };
  const sw = (k: keyof Schemas["ConfigVendas"], titulo: string, txt: string) => (
    <div className="cfg-row">
      <div>
        <b>{titulo}</b>
        <small>{txt}</small>
      </div>
      <Switch checked={!!c[k]} onChange={(v) => set(k, v as never)} label={titulo} />
    </div>
  );
  const txt = (k: "texto_introducao" | "texto_obs_orcamento" | "texto_obs_venda", titulo: string, dica: string) => (
    <Field label={titulo} hint={dica}>
      <textarea rows={3} value={c[k]} onChange={(e) => set(k, e.target.value)} aria-label={titulo} placeholder="Sem texto padrão." />
    </Field>
  );
  const salvar = async () => {
    setErros({});
    try {
      if (numeroAlterado(num.data)) {
        const atual = await api.call(api.client.PUT("/vendas-numeracao", { body: { ...n, atualizado_em: undefined, versao: n.atualizado_em } }));
        qc.setQueryData(["vendas-numeracao"], atual);
      }
      const { atualizado_em: versao, ...config } = c;
      const salvo = await api.call(api.client.PUT("/vendas-config", { body: { ...config, versao } }));
      setC(salvo);
      qc.setQueryData(["vendas-config"], salvo);
      setAlterado(false);
      qc.invalidateQueries({ queryKey: ["vendas-config"] });
      qc.invalidateQueries({ queryKey: ["vendas-numeracao"] });
      qc.invalidateQueries({ queryKey: ["estoque-config"] });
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
      if (e instanceof ApiError) {
        setErros(e.fields);
        if (temErrosDeCampo(e)) irParaErro();
      }
      toast(msgErro(e, "Não foi possível salvar."), "erro");
    }
  };
  salvarRef.current = salvar;
  return (
    <div className="form-body" style={{ maxWidth: 980 }}>
      <section className="fsec">
        <header>
          <h2>Regras de venda e estoque</h2>
          <p>Aplicam-se às vendas.</p>
        </header>
        {sw("vender_sem_estoque", "Vender produto sem estoque", "Desativado, o sistema bloqueia a venda sem saldo (mesma regra de estoque negativo do Estoque)")}
        {sw("vender_sem_pagamento", "Vender sem condição de pagamento", "Permite salvar a venda sem informar o pagamento")}
        <div className="cfg-row">
          <div>
            <b>Validade padrão do orçamento (dias)</b>
            <small>Orçamento novo sem validade recebe a data do orçamento mais estes dias. 0 não preenche.</small>
          </div>
          <InputInteiro min={0} max={365} vazio={0} value={c.validade_dias ?? 0} onChange={(n) => set("validade_dias", n ?? 0)} aria-label="Validade padrão do orçamento em dias" style={{ width: 90 }} />
        </div>
        <div className="cfg-row">
          <div>
            <b>Prazo padrão do vale-compra (dias)</b>
            <small>Vale novo (avulso ou de troca e devolução) vence após a emissão no número de dias informado. Vencido, não pode ser usado em venda, mas o saldo é mantido e pode ser prorrogado. 0 = o vale não vence.</small>
          </div>
          <InputInteiro min={0} max={3650} vazio={0} value={c.vale_validade_dias ?? 0} onChange={(n) => set("vale_validade_dias", n ?? 0)} aria-label="Prazo padrão do vale-compra em dias" style={{ width: 90 }} />
        </div>
        <div className="cfg-row">
          <div>
            <b>Venda aprovada sem andamento (dias)</b>
            <small>Prazo, em dias, após o qual uma venda aprovada sem lançamento financeiro gera aviso no sino (para quem ativar «Venda aprovada parada» nas preferências de notificações). 0 desativa.</small>
          </div>
          <InputInteiro min={0} max={90} vazio={0} value={c.pedido_parado_dias ?? 3} onChange={(n) => set("pedido_parado_dias", n ?? 0)} aria-label="Dias para avisar de venda aprovada sem andamento" style={{ width: 90 }} />
        </div>
        <div className="cfg-row">
          <div>
            <b>Venda abaixo do custo</b>
            <small>Avisar apenas exibe o aviso ao salvar. Bloquear exige o código de gerente (ou a permissão «Vender abaixo do custo»).</small>
          </div>
          <select value={c.abaixo_custo || "nao"} onChange={(e) => set("abaixo_custo", e.target.value as "nao")} aria-label="Venda abaixo do custo">
            <option value="nao">Não conferir</option>
            <option value="avisar">Avisar</option>
            <option value="bloquear">Bloquear</option>
          </select>
        </div>
        {sw("retomar_ativo", "Lembrar o vendedor de retomar orçamentos", "Orçamento aberto sem resposta ou próximo da validade gera item na Agenda e aviso no sino do vendedor. Nada é enviado ao cliente.")}
        {c.retomar_ativo && (
          <>
            <div className="cfg-row">
              <div>
                <b>Dias sem resposta</b>
                <small>Sem movimentação neste período, o orçamento entra na lista de retomada.</small>
              </div>
              <InputInteiro min={1} max={90} vazio={7} value={c.retomar_dias_sem_resposta ?? 7} onChange={(n) => set("retomar_dias_sem_resposta", n ?? 7)} aria-label="Dias sem resposta para retomar o orçamento" style={{ width: 90 }} />
            </div>
            <div className="cfg-row">
              <div>
                <b>Avisar antes da validade (dias)</b>
                <small>O orçamento entra na lista este número de dias antes de vencer.</small>
              </div>
              <InputInteiro min={0} max={30} vazio={0} value={c.retomar_antecedencia_dias ?? 2} onChange={(n) => set("retomar_antecedencia_dias", n ?? 0)} aria-label="Dias antes da validade para retomar o orçamento" style={{ width: 90 }} />
            </div>
          </>
        )}
      </section>
      <LembreteAssinatura edita={edita} />
      <section className="fsec">
        <header>
          <h2>Último número de cada registro</h2>
          <p>O número aplica-se apenas à loja atual. O próximo documento recebe o número seguinte.</p>
        </header>
        <div className="fgrid g4">
          <Field label="Orçamentos" error={erros.orcamentos} hint={`Próximo · ${n.orcamentos + 1}`}>
            <Input className="num" value={n.orcamentos} onChange={(e) => setN({ ...n, orcamentos: Number(digits(e.target.value)) || 0 })} aria-label="Último número de orçamentos" />
          </Field>
          <Field label="Vendas" error={erros.vendas} hint={`Próximo · ${n.vendas + 1}`}>
            <Input className="num" value={n.vendas} onChange={(e) => setN({ ...n, vendas: Number(digits(e.target.value)) || 0 })} aria-label="Último número de vendas" />
          </Field>
        </div>
      </section>
      <section className="fsec">
        <header>
          <h2>Textos padrão</h2>
          <p>Incluídos automaticamente em cada documento novo; podem ser alterados no próprio documento.</p>
        </header>
        <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr 1fr" }}>
          {txt("texto_introducao", "Introdução do orçamento", "Abertura de todo orçamento novo")}
          {txt("texto_obs_orcamento", "Observações do orçamento", "Fechamento de todo orçamento novo")}
          {txt("texto_obs_venda", "Observações externas da venda", "Em toda venda nova, visível para o cliente")}
        </div>
      </section>
      <section className="fsec" data-testid="cfg-proposta">
        <header>
          <h2>Modelo de proposta</h2>
          <p>Aplica-se ao orçamento: no link do cliente, na folha A4 e no PDF. A venda não é alterada.</p>
        </header>
        {sw("proposta_capa", "Capa da proposta", "Primeira folha com a logomarca, o título, o texto abaixo e os dados do cliente")}
        {c.proposta_capa && (
          <div className="fgrid" style={{ gridTemplateColumns: "minmax(0, 1fr)" }}>
            <Field label="Título da capa" hint="Vazio usa «Proposta comercial»">
              <input value={c.proposta_capa_titulo ?? ""} maxLength={80} onChange={(e) => set("proposta_capa_titulo", e.target.value)} aria-label="Título da capa" placeholder="Proposta comercial" />
            </Field>
            <Field label="Texto da capa" hint="Uma ou duas frases sob o título">
              <textarea rows={2} value={c.proposta_capa_texto ?? ""} maxLength={500} onChange={(e) => set("proposta_capa_texto", e.target.value)} aria-label="Texto da capa" />
            </Field>
          </div>
        )}
        {sw("proposta_fotos", "Fotos dos produtos", "Mostra a foto principal de cada produto e serviço ao lado do nome, nos itens do orçamento")}
        <div className="fgrid" style={{ gridTemplateColumns: "minmax(0, 1fr)" }}>
          <Field label="Condições comerciais" hint="Impresso no fim de todo orçamento: validade, garantia, entrega, pagamento">
            <textarea rows={4} value={c.proposta_condicoes ?? ""} maxLength={3000} onChange={(e) => set("proposta_condicoes", e.target.value)} aria-label="Condições comerciais" placeholder="Sem texto de condições." />
          </Field>
        </div>
      </section>
      <section className="fsec">
        <header>
          <h2>Formato da impressão</h2>
          <p>Aplica-se a orçamentos e vendas.</p>
        </header>
        <div className="cfg-row">
          <div>
            <b>Formato do pedido A4</b>
            <small>Geração da folha A4 dos pedidos</small>
          </div>
          <select value={c.formato_a4} onChange={(e) => set("formato_a4", e.target.value as "pdf")} aria-label="Formato do pedido A4">
            <option value="pdf">PDF</option>
            <option value="html">Página para imprimir</option>
          </select>
        </div>
        <div className="cfg-row">
          <div>
            <b>Tamanho da fonte no A4</b>
            <small>Texto dos itens e totais na folha</small>
          </div>
          <select value={c.fonte_a4} onChange={(e) => set("fonte_a4", Number(e.target.value))} aria-label="Tamanho da fonte no A4">
            {fontes(c.fonte_a4).map((x) => (
              <option key={x} value={x}>
                {x}px
              </option>
            ))}
          </select>
        </div>
        <div className="cfg-row">
          <div>
            <b>Tamanho da fonte no cupom</b>
            <small>Impressão em impressora térmica</small>
          </div>
          <select value={c.fonte_cupom} onChange={(e) => set("fonte_cupom", Number(e.target.value))} aria-label="Tamanho da fonte no cupom">
            {fontes(c.fonte_cupom).map((x) => (
              <option key={x} value={x}>
                {x}px
              </option>
            ))}
          </select>
        </div>
        {sw("cupom_presente", "Cupom de presente", "Libera nas vendas a impressão de cupom para presente (sem valores)")}
      </section>
      <section className="fsec">
        <header>
          <h2>Informações exibidas nos documentos</h2>
          <p>O que sai impresso e no link do cliente.</p>
        </header>
        <Tabs items={[{ value: "colunas_orcamento" as const, label: "No orçamento" }, { value: "colunas_venda" as const, label: "Na venda" }]} value={doc} onChange={setDoc} />
        {COLS.map(([k, titulo, grupo], i) => (
          <div key={k}>
            {(i === 0 || COLS[i - 1][2] !== grupo) && <small className="muted" style={{ display: "block", marginTop: 10, textTransform: "uppercase", letterSpacing: ".04em", fontSize: 11 }}>{grupo}</small>}
            <div className="cfg-row">
              <div>
                <b>{titulo}</b>
                <small>Impresso no documento {doc === "colunas_orcamento" ? "do orçamento" : "da venda"}.</small>
              </div>
              <Switch checked={c[doc].includes(k)} onChange={(v) => set(doc, v ? [...c[doc], k] : c[doc].filter((x) => x !== k))} label={titulo} />
            </div>
          </div>
        ))}
      </section>
      <section className="fsec">
        <header>
          <h2>Cupom</h2>
          <p>Mensagem impressa no fim do cupom das vendas.</p>
        </header>
        <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
          <Field label="Texto no final do cupom" hint="Cada linha do texto é uma linha no cupom. Em branco, é impresso OBRIGADO E VOLTE SEMPRE!">
            <textarea rows={4} value={c.texto_cupom} onChange={(e) => set("texto_cupom", e.target.value)} aria-label="Texto no final do cupom" />
          </Field>
          <Field label="Pré-visualização da impressão">
            <pre className="note" style={{ display: "block", textAlign: "center", fontFamily: "var(--mono, monospace)", whiteSpace: "pre-wrap" }}>{c.texto_cupom || "OBRIGADO E VOLTE SEMPRE!"}</pre>
          </Field>
        </div>
      </section>
      {edita && (
        <div className="savebar">
          <span className="muted">As regras valem para todos os usuários da empresa.</span>
          <div className="actions">
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-config-vendas">
              Salvar configurações
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
