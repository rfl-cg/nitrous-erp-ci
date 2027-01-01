import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { Schemas } from "@nitrous/api-client";
import { useState } from "react";
import { porcentagem } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { FUSO_BRASILIA, fmtDataHoraCurta } from "../../lib/datas";
import { Empty, Field, Input, InputInteiro, Select, Spinner, useConfirm, useToast } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { BotoesPagina } from "../../ui/Paginacao";
import "./marketing.css";

// CRM-G13: jornadas por gatilho. A jornada só guarda a regra; quem manda é a fila das promoções por e-mail (consentimento, bloqueios, janela das 8h às 20h).

type Jornada = Schemas["JornadaMarketing"];
type Gatilho = Jornada["gatilho"];
type Rascunho = Schemas["SalvarJornadaMarketing"];
const POR_PAGINA = 15;
const base = "/marketing/jornadas";
const gatilhos: { value: Gatilho; label: string }[] = [
  { value: "aniversario", label: "Aniversário do cliente" },
  { value: "pos_venda", label: "Pós-venda (dias depois da compra)" },
  { value: "reativacao", label: "Reativação (dias sem comprar)" },
];
const nova = (): Rascunho => ({ nome: "", gatilho: "aniversario", dias: 0, campanha_modelo_id: "", silencio_dias: 7 });

function descricaoDoGatilho(j: Pick<Jornada, "gatilho" | "dias">) {
  switch (j.gatilho) {
    case "aniversario": return "No dia do aniversário";
    case "pos_venda": return `${j.dias} ${j.dias === 1 ? "dia" : "dias"} depois da compra`;
    case "reativacao": return `Quando completa ${j.dias} ${j.dias === 1 ? "dia" : "dias"} sem comprar`;
  }
}

const percentual = (n: number, total: number) => (total ? porcentagem(n / total) : "—");

export function Jornadas() {
  const can = useCan();
  const [busca, setBusca] = useState("");
  const [gatilho, setGatilho] = useState<Gatilho | "">("");
  const [pagina, setPagina] = useState(1);
  const [edicao, setEdicao] = useState<Rascunho & { id?: string; ativa?: boolean }>();
  const lista = useQuery({
    queryKey: ["mk-jornadas", busca, gatilho, pagina], refetchInterval: 15000,
    queryFn: () => api.call(api.client.GET(base, { params: { query: { q: busca, gatilho: gatilho || undefined, page: pagina, per_page: POR_PAGINA } } })),
  });
  const estado = estadoDaLista(lista, lista.data?.total === 0);
  return <section className="mk-page mk-jornadas">
    <header className="mk-cabecalho">
      <h1>Jornadas por gatilho</h1>
      <div className="mk-actions">
        {can("marketing.promocoes.editar") && !edicao && <button className="btn primary" onClick={() => setEdicao(nova())}>Nova jornada</button>}
      </div>
    </header>
    <p>E-mails automáticos de relacionamento: no aniversário, após a compra e na inatividade do cliente. São enviados pela mesma fila das promoções: apenas para quem aceitou receber, fora dos bloqueios e entre 8h e 20h. Cada cliente recebe cada etapa uma vez por ocorrência.</p>
    {edicao && <Editor inicial={edicao} fechar={() => setEdicao(undefined)} />}
    <section className="mk-panel mk-campanhas">
      <h2>Jornadas</h2>
      <div className="mk-fields">
        <Field label="Buscar jornada"><Input value={busca} onChange={(e) => { setBusca(e.target.value); setPagina(1); }} /></Field>
        <Field label="Gatilho"><Select value={gatilho} placeholder="Todos" options={gatilhos}
          onChange={(e) => { setGatilho(e.target.value as Gatilho | ""); setPagina(1); }} /></Field>
      </div>
      {estado === "erro" && <ErroCarregar q={lista} oque="as jornadas" />}
      <AvisoAtualizar q={lista} />
      {lista.isLoading && <Spinner label="Carregando jornadas…" />}
      {estado === "vazio" && <Empty title="Nenhuma jornada encontrada." />}
      <ul className="mk-campaign-list">
        {lista.data?.items?.map((j) => <LinhaJornada key={j.id} j={j} editar={() => setEdicao({ ...j })} />)}
      </ul>
      {(lista.data?.total ?? 0) > POR_PAGINA && <div className="mk-actions">
        <BotoesPagina pagina={pagina} total={lista.data?.total} tamanho={POR_PAGINA} paginar={setPagina} />
      </div>}
    </section>
  </section>;
}

function LinhaJornada({ j, editar }: { j: Jornada; editar: () => void }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node: confirmNode } = useConfirm();
  const acao = useMutation({
    mutationFn: (a: "ativar" | "desativar") => api.call(api.client.POST(`/marketing/jornadas/{id}/${a}`, { params: { path: { id: j.id } } })),
    onSuccess: (_, a) => {
      void qc.invalidateQueries({ queryKey: ["mk-jornadas"] });
      toast(a === "ativar" ? "Jornada ativada." : "Jornada desativada.", "ok");
    },
    onError: (e) => toast(e.message, "erro"),
  });
  return <li className="mk-campaign-row">
    <div><strong>{j.nome}</strong>
      <div>{descricaoDoGatilho(j)}</div>
      <small>Modelo: {j.campanha_modelo_nome || "—"} · intervalo mínimo de {j.silencio_dias} {j.silencio_dias === 1 ? "dia" : "dias"} por cliente</small>
    </div>
    <div><span className="mk-situacao">{j.ativa ? "Ativa" : "Desativada"}</span>
      {j.ultima_rodada_em && <div><small>Última rodada: {fmtDataHoraCurta(j.ultima_rodada_em, FUSO_BRASILIA)}</small></div>}
    </div>
    <div className="mk-actions">
      {can("marketing.promocoes.editar") && <button className="btn" onClick={editar}>Editar</button>}
      {can("marketing.promocoes.enviar") && (j.ativa
        ? <button className="btn" disabled={acao.isPending} onClick={async () => {
          if (await confirm("Desativar a jornada?", "A jornada deixa de criar envios e os pendentes na fila são cancelados. Os participantes continuam registrados.", "Desativar", true)) acao.mutate("desativar");
        }}>Desativar</button>
        : <button className="btn primary" disabled={acao.isPending} onClick={async () => {
          if (await confirm("Ativar a jornada?", "A partir de agora, diariamente os clientes que atenderem ao gatilho entram na fila de e-mails (sem considerar o passado). Confira o modelo antes.", "Ativar")) acao.mutate("ativar");
        }}>Ativar</button>)}
    </div>
    {j.ultimo_erro && <p role="alert" className="mk-jornada-erro">{j.ultimo_erro}</p>}
    <dl className="mk-campaign-totais">
      <div><dt>Participantes</dt><dd>{j.disparos}</dd></div>
      <div><dt>Enviados</dt><dd>{j.totais.enviados}</dd></div>
      <div><dt>Entregues</dt><dd>{j.totais.entregues}</dd></div>
      <div><dt>Abertos</dt><dd>{percentual(j.totais.abertos, j.totais.entregues)}</dd></div>
      <div><dt>Cliques</dt><dd>{percentual(j.totais.cliques, j.totais.entregues)}</dd></div>
      <div><dt>Descadastros</dt><dd>{j.totais.descadastros}</dd></div>
    </dl>
    {confirmNode}
  </li>;
}

function Editor({ inicial, fechar }: { inicial: Rascunho & { id?: string; ativa?: boolean }; fechar: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [form, setForm] = useState(inicial);
  const modelos = useQuery({
    queryKey: ["mk-jornada-modelos"],
    queryFn: () => api.call(api.client.GET("/marketing/campanhas", { params: { query: { per_page: 100, order: "desc" } } })),
  });
  const salvar = useMutation({
    mutationFn: () => {
      const body: Rascunho = { nome: form.nome.trim(), gatilho: form.gatilho, dias: form.gatilho === "aniversario" ? 0 : (form.dias ?? 0),
        campanha_modelo_id: form.campanha_modelo_id, silencio_dias: form.silencio_dias, versao: form.versao };
      return inicial.id
        ? api.call(api.client.PUT("/marketing/jornadas/{id}", { params: { path: { id: inicial.id } }, body }))
        : api.call(api.client.POST(base, { body }));
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["mk-jornadas"] });
      toast(inicial.id ? "Jornada salva." : "Jornada criada desativada. Ative quando estiver pronta.", "ok");
      fechar();
    },
    onError: (e) => toast(e.message, "erro"),
  });
  const usaDias = form.gatilho !== "aniversario";
  const ligada = !!inicial.ativa; // ligada, só o nome muda: o resto exige desativar antes (a ativação vale para a regra ligada)
  const pronto = !!form.nome.trim() && !!form.campanha_modelo_id && (!usaDias || (!!form.dias && form.dias >= 1));
  return <form className="mk-panel mk-jornada-form" aria-label={inicial.id ? "Editar jornada" : "Nova jornada"}
    onSubmit={(e) => { e.preventDefault(); if (pronto) salvar.mutate(); }}>
    <h2>{inicial.id ? "Editar jornada" : "Nova jornada"}</h2>
    <div className="mk-fields">
      <Field label="Nome"><Input value={form.nome} maxLength={100} required onChange={(e) => setForm({ ...form, nome: e.target.value })} /></Field>
      <Field label="Gatilho"><Select value={form.gatilho} options={gatilhos} disabled={ligada}
        onChange={(e) => setForm({ ...form, gatilho: e.target.value as Gatilho, dias: e.target.value === "aniversario" ? 0 : (form.dias || 7) })} /></Field>
      {usaDias && <Field label={form.gatilho === "pos_venda" ? "Dias depois da compra" : "Dias sem comprar"}>
        <InputInteiro min={1} max={3650} disabled={ligada} value={form.dias || null} onChange={(n) => setForm({ ...form, dias: n ?? 0 })} />
      </Field>}
      <Field label="Intervalo mínimo por cliente (dias)">
        <InputInteiro min={0} max={365} disabled={ligada} value={form.silencio_dias} onChange={(n) => setForm({ ...form, silencio_dias: n ?? 0 })} />
      </Field>
    </div>
    <div className="mk-fields">
      <Field label="Promoção modelo"><Select value={form.campanha_modelo_id} placeholder="Selecione" required disabled={ligada}
        options={(modelos.data?.items ?? []).map((c) => ({ value: c.id, label: c.nome }))}
        onChange={(e) => setForm({ ...form, campanha_modelo_id: e.target.value })} /></Field>
    </div>
    <ErroOpcoes q={modelos} oque="as promoções modelo" compacto />
    {ligada && <p role="status"><small>A jornada está ativa: apenas o nome pode ser alterado. Desative para alterar o gatilho, os dias, o intervalo ou o modelo.</small></p>}
    <p><small>O assunto, o remetente e o conteúdo vêm da promoção modelo (crie ou ajuste em Promoções por e-mail); o público dela é ignorado, pois o gatilho define os destinatários.
      {form.gatilho === "aniversario" && " Quem nasceu em 29/02 recebe em 28/02 nos anos que não são bissextos."}
      {" "}A ativação da jornada não envia mensagens retroativas: apenas gatilhos a partir da ativação.</small></p>
    <div className="mk-actions">
      <button type="button" className="btn ghost" onClick={fechar}>Cancelar</button>
      <button className="btn primary" disabled={!pronto || salvar.isPending}>{salvar.isPending ? "Salvando…" : "Salvar jornada"}</button>
    </div>
  </form>;
}
