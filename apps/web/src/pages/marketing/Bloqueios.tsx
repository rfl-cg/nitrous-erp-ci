import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { lerTodasAsPaginas, salvarCsv } from "../../lib/csv";
import { useState } from "react";
import { api, useCan } from "../../lib/session";
import { Empty, Field, Input, Spinner, useToast } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { useExportarCsv } from "../../ui/useExportarCsv";
import "./marketing.css";
import { fmtData } from "../../lib/datas";
import { BotoesPagina } from "../../ui/Paginacao";

const motivos = [
  ["descadastro", "Descadastro"], ["devolvido", "Devolvido"], ["spam", "Spam"], ["pedido", "Pedido do cliente"], ["manual", "Manual"],
];
const abas = [["", "Todos"], ...motivos.slice(0, 3), ["manual_pedido", "Manual e pedido"]];
const rota = "/marketing/bloqueios";

export function Bloqueios() {
  const pode = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const [busca, setBusca] = useState("");
  const [motivo, setMotivo] = useState("");
  const [pagina, setPagina] = useState(1);
  const [emails, setEmails] = useState("");
  const lista = useQuery({
    queryKey: ["mk-bloqueios", busca, motivo, pagina],
    queryFn: () => api.call(api.client.GET(rota, { params: { query: { q: busca, motivo, page: pagina } } })),
  });
  const estado = estadoDaLista(lista, !lista.data?.items?.length);
  const acao = useMutation({
    mutationFn: (id?: string) => id ? api.call(api.client.DELETE("/marketing/bloqueios/{id}", { params: { path: { id } } }))
      : api.call(api.client.POST(rota, { body: { emails: emails.split(/[;,\n]/).map((e) => e.trim()).filter(Boolean) } })),
    onSuccess: (_, id) => {
      if (!id) setEmails("");
      setPagina(1);
      void qc.invalidateQueries({ queryKey: ["mk-bloqueios"] });
      void qc.invalidateQueries({ queryKey: ["mk-contagem"] });
    },
    onError: (erro) => toast(erro.message, "erro"),
  });
  const { exportar, exportando } = useExportarCsv(async () => {
    const itens = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET(rota, { params: { query: { q: busca, motivo, page, per_page } } })), { porPagina: 100, avisar: toast });
    const linhas = [["E-mail", "Cliente", "Motivo", "Promoção", "Desde"], ...itens.map((item) => [item.email, item.cliente ?? "",
      motivos.find(([value]) => value === item.motivo)?.[1] ?? item.motivo, item.promocao ?? "", item.criado_em])];
    salvarCsv(linhas, "bloqueios-promocoes.csv");
  }, "Não foi possível exportar os bloqueios.");
  return <section className="mk-page">
    <h1>Descadastros e bloqueios</h1>
    <p>Endereços bloqueados são excluídos das promoções mesmo com consentimento ativo. Descadastro e spam exigem novo pedido do cliente.</p>
    <button className="btn" disabled={!lista.data?.total || exportando} onClick={() => void exportar()}>{exportando ? "Exportando…" : "Exportar"}</button>
    {pode("marketing.bloqueios.editar") && <form className="mk-panel mk-fields" onSubmit={(e) => { e.preventDefault(); acao.mutate(undefined); }}>
      <Field label="E-mails a bloquear"><textarea value={emails} onChange={(e) => setEmails(e.target.value)} placeholder="Um e-mail por linha" required /></Field>
      <button className="btn primary" disabled={acao.isPending}>Bloquear e-mails</button>
    </form>}
    <div className="mk-fields">
      <Field label="Buscar e-mail ou cliente"><Input value={busca} onChange={(e) => { setBusca(e.target.value); setPagina(1); }} /></Field>
    </div>
    <div className="mk-fields" role="group" aria-label="Filtrar por motivo">
      {abas.map(([value, label]) => <button className={`btn ${motivo === value ? "primary" : ""}`} type="button"
        key={value} aria-pressed={motivo === value} onClick={() => { setMotivo(value); setPagina(1); }}>
        {label}{lista.data && ` (${lista.data.totais_por_motivo[value || "todos"] ?? 0})`}
      </button>)}
    </div>
    {estado === "erro" && <ErroCarregar q={lista} oque="os bloqueios" />}
    <AvisoAtualizar q={lista} />
    {estado === "carregando" && <Spinner label="Carregando bloqueios…" />}
    {estado === "vazio" && <Empty title="Nenhum bloqueio encontrado." />}
    {estado === "ok" && lista.data && <table aria-label="Descadastros e bloqueios" className="mk-block-table" role="table">
      <thead role="rowgroup"><tr role="row"><th>E-mail</th><th>Cliente</th><th>Motivo</th><th>Promoção</th><th>Desde</th><th>Ações</th></tr></thead>
      <tbody role="rowgroup">{lista.data.items?.map((item) => <tr role="row" key={item.id}>
        <td role="cell" data-label="E-mail"><strong>{item.motivo === "descadastro" ? item.email.replace(/^(.).*@/, "$1•••@") : item.email}</strong></td>
        <td role="cell" data-label="Cliente">{item.cliente || "—"}</td>
        <td role="cell" data-label="Motivo">{motivos.find(([value]) => value === item.motivo)?.[1]}</td>
        <td role="cell" data-label="Promoção">{item.promocao || "—"}</td>
        <td role="cell" data-label="Desde"><time dateTime={item.criado_em}>{fmtData(item.criado_em)}</time></td>
        <td role="cell">{pode("marketing.bloqueios.editar") && ["manual", "devolvido"].includes(item.motivo) &&
          <button className="btn" disabled={acao.isPending} onClick={() => acao.mutate(item.id)}>Liberar</button>}</td>
      </tr>)}</tbody>
    </table>}
    {lista.data && lista.data.total > lista.data.per_page && <div className="mk-fields">
      <BotoesPagina pagina={pagina} total={lista.data.total} tamanho={lista.data.per_page} paginar={setPagina} meio={<span>Página {pagina}</span>} />
    </div>}
  </section>;
}
