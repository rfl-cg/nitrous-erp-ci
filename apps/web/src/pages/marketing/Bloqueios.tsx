import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { Empty, Field, Input, Spinner } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar } from "../../ui/ErroCarregar";
import { fmtData } from "../../lib/datas";
import { BotoesPagina } from "../../ui/Paginacao";
import {
  ABAS_BLOQUEIO,
  mascararEmailBloqueio,
  podeLiberarBloqueio,
  rotuloMotivoBloqueio,
  useBloqueios,
} from "./bloqueios-regras";
import "./marketing.css";

const BloqueiosCelular = lazy(() => import("./celular/BloqueiosCelular"));

export function Bloqueios() {
  return <VistaPorModo celular={<BloqueiosCelular />} mesa={<BloqueiosMesa />} />;
}

function BloqueiosMesa() {
  const st = useBloqueios({ protegido: false, confirmarLiberar: false });
  return <section className="mk-page">
    <h1>Descadastros e bloqueios</h1>
    <p>Endereços bloqueados são excluídos das promoções mesmo com consentimento ativo. Descadastro e spam exigem novo pedido do cliente.</p>
    <button className="btn" disabled={!st.lista.data?.total || st.exportando} onClick={() => void st.exportar()}>{st.exportando ? "Exportando…" : "Exportar"}</button>
    {st.pode("marketing.bloqueios.editar") && <form className="mk-panel mk-fields" onSubmit={(e) => { e.preventDefault(); void st.bloquear(undefined, () => st.setBloquearAberto(false)); }}>
      <Field label="E-mails a bloquear"><textarea value={st.emails} onChange={(e) => st.setEmails(e.target.value)} placeholder="Um e-mail por linha" required /></Field>
      <button className="btn primary" disabled={st.ocupado}>Bloquear e-mails</button>
    </form>}
    <div className="mk-fields">
      <Field label="Buscar e-mail ou cliente"><Input value={st.busca} onChange={(e) => st.mudarBusca(e.target.value)} /></Field>
    </div>
    <div className="mk-fields" role="group" aria-label="Filtrar por motivo">
      {ABAS_BLOQUEIO.map(([value, label]) => <button className={`btn ${st.motivo === value ? "primary" : ""}`} type="button"
        key={value} aria-pressed={st.motivo === value} onClick={() => st.mudarMotivo(value)}>
        {label}{st.lista.data && ` (${st.lista.data.totais_por_motivo[value || "todos"] ?? 0})`}
      </button>)}
    </div>
    {st.estado === "erro" && <ErroCarregar q={st.lista} oque="os bloqueios" />}
    <AvisoAtualizar q={st.lista} />
    {st.estado === "carregando" && <Spinner label="Carregando bloqueios…" />}
    {st.estado === "vazio" && <Empty title="Nenhum bloqueio encontrado." />}
    {st.estado === "ok" && st.lista.data && <table aria-label="Descadastros e bloqueios" className="mk-block-table" role="table">
      <thead role="rowgroup"><tr role="row"><th>E-mail</th><th>Cliente</th><th>Motivo</th><th>Promoção</th><th>Desde</th><th>Ações</th></tr></thead>
      <tbody role="rowgroup">{st.lista.data.items?.map((item) => <tr role="row" key={item.id}>
        <td role="cell" data-label="E-mail"><strong>{mascararEmailBloqueio(item)}</strong></td>
        <td role="cell" data-label="Cliente">{item.cliente || "—"}</td>
        <td role="cell" data-label="Motivo">{rotuloMotivoBloqueio(item.motivo)}</td>
        <td role="cell" data-label="Promoção">{item.promocao || "—"}</td>
        <td role="cell" data-label="Desde"><time dateTime={item.criado_em}>{fmtData(item.criado_em)}</time></td>
        <td role="cell">{st.pode("marketing.bloqueios.editar") && podeLiberarBloqueio(item.motivo) &&
          <button className="btn" disabled={st.ocupado} onClick={() => void st.liberar(item)}>Liberar</button>}</td>
      </tr>)}</tbody>
    </table>}
    {st.lista.data && st.lista.data.total > st.lista.data.per_page && <div className="mk-fields">
      <BotoesPagina pagina={st.pagina} total={st.lista.data.total} tamanho={st.lista.data.per_page} paginar={st.setPagina} meio={<span>Página {st.pagina}</span>} />
    </div>}
    {st.confirmNode}
  </section>;
}
