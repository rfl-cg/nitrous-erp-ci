import { DownloadSimple, EnvelopeSimple, FileText, Receipt } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { msgErroSimples } from "../../lib/erro";
import { brl } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { Empty, Field, Input, Modal, Select, Spinner, useToast } from "../../ui/ui";
import { addDias, hojeISO } from "../agenda/comum";
import { dataBRd } from "../estoque/comum";

const TIPO: Record<string, string> = { titulo: "Conta", baixa: "Baixa", devolucao: "Devolução", vale: "Vale" };

/**
 * «Extrato» (CAD-03) da ficha do cliente e do fornecedor: contas, baixas, saldo e vencido do período, com PDF, CSV e e-mail.
 * Fica fora do pacote da ficha: só é baixado quando alguém toca no botão.
 */
export default function ExtratoPessoa({ id, nome, papel, aberto, onFechar }: { id: string; nome: string; papel: "cliente" | "fornecedor"; aberto: boolean; onFechar: () => void }) {
  const toast = useToast();
  const can = useCan();
  const [de, setDe] = useState(() => addDias(hojeISO(), -90));
  const [ate, setAte] = useState(hojeISO);
  const [para, setPara] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const valido = !!de && !!ate && de <= ate;
  const q = useQuery({
    queryKey: ["extrato-pessoa", id, de, ate],
    enabled: aberto && valido,
    queryFn: () => api.call(api.client.GET("/pessoas/{id}/extrato", { params: { path: { id }, query: { de, ate } } })),
  });
  const e = q.data;
  const emails = e?.emails ?? [];
  const destino = emails.includes(para) ? para : (emails[0] ?? "");
  const podeEnviar = can(papel === "cliente" ? "financeiro.receber.editar" : "financeiro.pagar.editar");
  const { baixar: baixarArquivo, baixando } = useBaixarArquivo();
  const baixar = (formato: "pdf" | "csv") => baixarArquivo(`/pessoas/${id}/extrato/arquivo?formato=${formato}&de=${de}&ate=${ate}`, { falha: "Não foi possível gerar o extrato." });
  const enviar = async () => {
    setOcupado(true);
    try {
      const r = await api.call(api.client.POST("/pessoas/{id}/extrato/email", { params: { path: { id } }, body: { de, ate, para: destino } }));
      if (r.sem_email) toast("O envio de e-mail não está configurado neste ambiente.", "erro");
      else toast(`Extrato enviado para ${r.para}.`, "ok");
    } catch (x) {
      toast(msgErroSimples(x, "Não foi possível enviar o e-mail."), "erro");
    } finally {
      setOcupado(false);
    }
  };

  const saldoRotulo = papel === "fornecedor" ? "Saldo a pagar" : "Saldo devedor";
  return (
    <Modal
      open={aberto}
      onClose={onFechar}
      wide
      title={`Extrato de ${nome}`}
      footer={
        <>
          <button className="btn ghost" onClick={onFechar}>
            Fechar
          </button>
          <button className="btn" disabled={!valido || ocupado || baixando} onClick={() => baixar("csv")} data-testid="extrato-csv">
            <DownloadSimple className="ic" />
            CSV
          </button>
          <button className="btn primary" disabled={!valido || ocupado || baixando} onClick={() => baixar("pdf")} data-testid="extrato-pdf">
            <FileText className="ic" />
            PDF
          </button>
        </>
      }
    >
      <div className="fgrid g4" style={{ marginBottom: 12 }}>
        <Field label="De">
          <Input type="date" value={de} onChange={(ev) => setDe(ev.target.value)} data-testid="extrato-de" />
        </Field>
        <Field label="Até">
          <Input type="date" value={ate} onChange={(ev) => setAte(ev.target.value)} data-testid="extrato-ate" />
        </Field>
        {podeEnviar && (
          <Field label="Enviar por e-mail para" como="div" span={2} hint={emails.length === 0 ? "Cadastre um e-mail na ficha para enviar" : undefined}>
            <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
              {emails.length > 1 ? (
                <Select aria-label="Enviar por e-mail para" value={destino} onChange={(ev) => setPara(ev.target.value)} options={emails.map((m) => ({ value: m, label: m }))} data-testid="extrato-para" />
              ) : (
                <span data-testid="extrato-para" className="muted" style={{ alignSelf: "center" }}>{destino || "sem e-mail cadastrado"}</span>
              )}
              <button className="btn" disabled={!valido || ocupado || !destino} onClick={enviar} data-testid="extrato-enviar">
                <EnvelopeSimple className="ic" />
                Enviar
              </button>
            </div>
          </Field>
        )}
      </div>
      {!valido ? (
        <Empty title="Período inválido" text="A data inicial precisa ser igual ou anterior à final." />
      ) : q.isLoading ? (
        <Spinner />
      ) : q.error || !e ? (
        <Empty title="Não foi possível montar o extrato" text={msgErroSimples(q.error, "Tente de novo.")} />
      ) : (
        <>
          <dl className="resumo-extrato" data-testid="extrato-resumo" style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(150px, 1fr))", gap: 12, margin: "0 0 12px" }}>
            {[
              ["Saldo anterior", e.saldo_anterior],
              ["Débitos", e.total_debitos],
              ["Créditos", e.total_creditos],
              [saldoRotulo, e.saldo_final],
              ["Vencido hoje", e.vencido],
              ...(e.limite?.limite != null ? [["Limite disponível", e.limite.disponivel ?? ""]] : []),
            ].map(([k, v]) => (
              <div key={k}>
                <dt className="muted" style={{ fontSize: "var(--fs-sm)" }}>
                  {k}
                </dt>
                <dd className="num" style={{ margin: 0, fontWeight: 600 }} data-testid={k === saldoRotulo ? "extrato-saldo-final" : undefined}>
                  {brl(v)}
                </dd>
              </div>
            ))}
          </dl>
          {e.linhas.length === 0 ? (
            <Empty icon={<Receipt className="ic" style={{ width: 26, height: 26 }} />} title="Nenhum movimento no período" text="Escolha outro período para ver contas e baixas." />
          ) : (
            <TabelaResponsiva
              rotulo={`Extrato de ${nome}`}
              className="table-wrap"
              colunas={[
                { id: "data", label: "Data", prioridade: 1 },
                { id: "tipo", label: "Tipo", prioridade: 2 },
                { id: "descricao", label: "Descrição", prioridade: 1 },
                { id: "debito", label: "Débito", prioridade: 1 },
                { id: "credito", label: "Crédito", prioridade: 1 },
                { id: "saldo", label: "Saldo", prioridade: 1 },
              ]}
            >
              <table data-testid="extrato-tabela">
                <thead>
                  <tr>
                    <th>Data</th>
                    <th>Tipo</th>
                    <th>Descrição</th>
                    <th className="r">Débito</th>
                    <th className="r">Crédito</th>
                    <th className="r">Saldo</th>
                  </tr>
                </thead>
                <tbody>
                  {e.linhas.map((l, i) => (
                    <tr key={i} data-testid="extrato-linha">
                      <td className="num">{dataBRd(l.data)}</td>
                      <td>{TIPO[l.tipo] ?? l.tipo}</td>
                      <td>
                        {l.numero != null && <span className="mono">#{l.numero} </span>}
                        {l.descricao}
                        {(l.tipo === "devolucao" || l.tipo === "vale") && <small className="muted"> · {brl(l.informativo)} (informativo)</small>}
                      </td>
                      <td className="r num">{l.tipo === "titulo" ? brl(l.debito) : ""}</td>
                      <td className="r num">{l.tipo === "baixa" ? brl(l.credito) : ""}</td>
                      <td className="r num">{l.tipo === "devolucao" || l.tipo === "vale" ? "" : brl(l.saldo)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </TabelaResponsiva>
          )}
        </>
      )}
    </Modal>
  );
}
