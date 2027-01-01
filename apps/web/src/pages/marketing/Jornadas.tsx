import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { useCan } from "../../lib/session";
import { FUSO_BRASILIA, fmtDataHoraCurta } from "../../lib/datas";
import { Empty, Field, Input, InputInteiro, Select, Spinner } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes } from "../../ui/ErroCarregar";
import { BotoesPagina } from "../../ui/Paginacao";
import {
  descricaoDoGatilho,
  GATILHOS_JORNADA,
  percentualJornada,
  POR_PAGINA_JORNADAS,
  useJornadaAcoes,
  useJornadaEditor,
  useJornadas,
  type GatilhoJornada,
  type JornadaMarketing,
  type RascunhoJornada,
} from "./jornadas-regras";
import "./marketing.css";

// CRM-G13: jornadas por gatilho. A jornada só guarda a regra; quem manda é a fila das promoções por e-mail (consentimento, bloqueios, janela das 8h às 20h).

const JornadasCelular = lazy(() => import("./celular/JornadasCelular"));

export function Jornadas() {
  return <VistaPorModo celular={<JornadasCelular />} mesa={<JornadasMesa />} />;
}

function JornadasMesa() {
  const st = useJornadas();
  return <section className="mk-page mk-jornadas">
    <header className="mk-cabecalho">
      <h1>Jornadas por gatilho</h1>
      <div className="mk-actions">
        {st.can("marketing.promocoes.editar") && !st.edicao && <button className="btn primary" onClick={st.abrirNova}>Nova jornada</button>}
      </div>
    </header>
    <p>E-mails automáticos de relacionamento: no aniversário, após a compra e na inatividade do cliente. São enviados pela mesma fila das promoções: apenas para quem aceitou receber, fora dos bloqueios e entre 8h e 20h. Cada cliente recebe cada etapa uma vez por ocorrência.</p>
    {st.edicao && <Editor key={st.abertura} inicial={st.edicao} abertura={st.abertura} fechar={st.fecharEdicao} />}
    <section className="mk-panel mk-campanhas">
      <h2>Jornadas</h2>
      <div className="mk-fields">
        <Field label="Buscar jornada"><Input value={st.busca} onChange={(e) => st.mudarBusca(e.target.value)} /></Field>
        <Field label="Gatilho"><Select value={st.gatilho} placeholder="Todos" options={GATILHOS_JORNADA}
          onChange={(e) => st.mudarGatilho(e.target.value as GatilhoJornada | "")} /></Field>
      </div>
      {st.estado === "erro" && <ErroCarregar q={st.lista} oque="as jornadas" />}
      <AvisoAtualizar q={st.lista} />
      {st.lista.isLoading && <Spinner label="Carregando jornadas…" />}
      {st.estado === "vazio" && <Empty title="Nenhuma jornada encontrada." />}
      <ul className="mk-campaign-list">
        {st.lista.data?.items?.map((j) => <LinhaJornada key={j.id} j={j} editar={() => st.abrirEdicao(j)} />)}
      </ul>
      {(st.lista.data?.total ?? 0) > POR_PAGINA_JORNADAS && <div className="mk-actions">
        <BotoesPagina pagina={st.pagina} total={st.lista.data?.total} tamanho={POR_PAGINA_JORNADAS} paginar={st.setPagina} />
      </div>}
    </section>
  </section>;
}

function LinhaJornada({ j, editar }: { j: JornadaMarketing; editar: () => void }) {
  const can = useCan();
  const acoes = useJornadaAcoes({ id: j.id });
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
        ? <button className="btn" disabled={acoes.ocupado} onClick={() => void acoes.alternar(j)}>Desativar</button>
        : <button className="btn primary" disabled={acoes.ocupado} onClick={() => void acoes.alternar(j)}>Ativar</button>)}
    </div>
    {j.ultimo_erro && <p role="alert" className="mk-jornada-erro">{j.ultimo_erro}</p>}
    <dl className="mk-campaign-totais">
      <div><dt>Participantes</dt><dd>{j.disparos}</dd></div>
      <div><dt>Enviados</dt><dd>{j.totais.enviados}</dd></div>
      <div><dt>Entregues</dt><dd>{j.totais.entregues}</dd></div>
      <div><dt>Abertos</dt><dd>{percentualJornada(j.totais.abertos, j.totais.entregues)}</dd></div>
      <div><dt>Cliques</dt><dd>{percentualJornada(j.totais.cliques, j.totais.entregues)}</dd></div>
      <div><dt>Descadastros</dt><dd>{j.totais.descadastros}</dd></div>
    </dl>
    {acoes.confirmNode}
  </li>;
}

function Editor({ inicial, abertura, fechar }: { inicial: RascunhoJornada & { id?: string; ativa?: boolean }; abertura: number; fechar: () => void }) {
  const ed = useJornadaEditor({ inicial, abertura, fechar });
  return <form className="mk-panel mk-jornada-form" aria-label={inicial.id ? "Editar jornada" : "Nova jornada"}
    onSubmit={(e) => { e.preventDefault(); if (ed.pronto) void ed.salvar(); }}>
    <h2>{inicial.id ? "Editar jornada" : "Nova jornada"}</h2>
    <div className="mk-fields">
      <Field label="Nome"><Input value={ed.form.nome} maxLength={100} required onChange={(e) => ed.setForm({ ...ed.form, nome: e.target.value })} /></Field>
      <Field label="Gatilho"><Select value={ed.form.gatilho} options={GATILHOS_JORNADA} disabled={ed.ligada}
        onChange={(e) => ed.setForm({ ...ed.form, gatilho: e.target.value as GatilhoJornada, dias: e.target.value === "aniversario" ? 0 : (ed.form.dias || 7) })} /></Field>
      {ed.usaDias && <Field label={ed.form.gatilho === "pos_venda" ? "Dias depois da compra" : "Dias sem comprar"}>
        <InputInteiro min={1} max={3650} disabled={ed.ligada} value={ed.form.dias || null} onChange={(n) => ed.setForm({ ...ed.form, dias: n ?? 0 })} />
      </Field>}
      <Field label="Intervalo mínimo por cliente (dias)">
        <InputInteiro min={0} max={365} disabled={ed.ligada} value={ed.form.silencio_dias} onChange={(n) => ed.setForm({ ...ed.form, silencio_dias: n ?? 0 })} />
      </Field>
    </div>
    <div className="mk-fields">
      <Field label="Promoção modelo"><Select value={ed.form.campanha_modelo_id} placeholder="Selecione" required disabled={ed.ligada}
        options={(ed.modelos.data?.items ?? []).map((c) => ({ value: c.id, label: c.nome }))}
        onChange={(e) => ed.setForm({ ...ed.form, campanha_modelo_id: e.target.value })} /></Field>
    </div>
    <ErroOpcoes q={ed.modelos} oque="as promoções modelo" compacto />
    {ed.ligada && <p role="status"><small>A jornada está ativa: apenas o nome pode ser alterado. Desative para alterar o gatilho, os dias, o intervalo ou o modelo.</small></p>}
    <p><small>O assunto, o remetente e o conteúdo vêm da promoção modelo (crie ou ajuste em Promoções por e-mail); o público dela é ignorado, pois o gatilho define os destinatários.
      {ed.form.gatilho === "aniversario" && " Quem nasceu em 29/02 recebe em 28/02 nos anos que não são bissextos."}
      {" "}A ativação da jornada não envia mensagens retroativas: apenas gatilhos a partir da ativação.</small></p>
    <div className="mk-actions">
      <button type="button" className="btn ghost" onClick={ed.descartar}>Cancelar</button>
      <button className="btn primary" disabled={!ed.pronto || ed.salvando}>{ed.salvando ? "Salvando…" : "Salvar jornada"}</button>
    </div>
  </form>;
}
