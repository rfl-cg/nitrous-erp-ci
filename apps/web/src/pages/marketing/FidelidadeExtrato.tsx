import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { dataBR } from "../../lib/format";
import { fmtDiaISO } from "../../lib/datas";
import { inteiro } from "../../lib/numeros";
import { api } from "../../lib/session";
import { Spinner } from "../../ui/ui";
import "./marketing.css";

const MOTIVOS: Record<string, string> = {
  venda: "Ganho na venda", ajuste: "Ajuste da venda editada", resgate_cancelado: "Pontos devolvidos (vale cancelado)", resgate: "Resgate em vale-compra",
  devolucao: "Estorno por devolução", cancelamento: "Estorno por cancelamento", expiracao: "Pontos vencidos", mesclagem: "Cadastros mesclados", mesclagem_divida: "Cadastros mesclados",
};
const pts = (n: number) => `${n > 0 ? "+" : ""}${inteiro(n)}`;

/** Saldo e extrato de pontos de um cliente. Só leitura: a ficha do cliente e a tela de Fidelidade usam o mesmo componente. */
export function FidelidadeExtrato({ clienteId }: { clienteId: string }) {
  const [pagina, setPagina] = useState(1);
  const q = useQuery({
    queryKey: ["fidelidade", "extrato", clienteId, pagina],
    placeholderData: keepPreviousData,
    queryFn: () => api.call(api.client.GET("/clientes/{id}/fidelidade", { params: { path: { id: clienteId }, query: { page: pagina } } })),
  });
  if (q.isLoading) return <Spinner />;
  if (q.isError || !q.data) return <p role="alert">{q.error?.message ?? "Não foi possível carregar os pontos."}</p>;
  const d = q.data;
  const m = d.movimentos;
  return (
    <div className="fid-extrato">
      <dl className="fid-resumo">
        <div>
          <dt>Saldo de pontos</dt>
          <dd data-testid="fid-saldo">{inteiro(d.saldo)}</dd>
        </div>
        <div>
          <dt>A vencer</dt>
          <dd>{d.a_vencer > 0 ? `${inteiro(d.a_vencer)} em ${fmtDiaISO(d.vence_em)}` : "Nenhum ponto vence em breve"}</dd>
        </div>
        <div>
          <dt>Aviso por e-mail</dt>
          <dd>{d.aceita_avisos ? "Aceita promoções por e-mail" : "Não aceitou receber e-mails"}</dd>
        </div>
      </dl>
      {d.saldo < 0 && (
        <p role="status" className="fid-aviso" data-testid="fid-negativo">
          Saldo negativo: uma venda cujos pontos já foram utilizados foi devolvida. O resgate fica bloqueado até o cliente acumular pontos novamente.
        </p>
      )}
      {d.saldo > 0 && d.disponivel < d.saldo && (
        <p className="muted">Pontos disponíveis hoje: {inteiro(Math.max(d.disponivel, 0))} (os demais já venceram e são removidos do saldo na próxima rotina diária).</p>
      )}
      {m.items?.length ? (
        <table className="mk-block-table fid-tabela" aria-label="Extrato de pontos">
          <thead>
            <tr>
              <th>Data</th>
              <th>Movimento</th>
              <th>Pontos</th>
              <th>Detalhe</th>
            </tr>
          </thead>
          <tbody>
            {m.items.map((x) => (
              <tr key={x.id}>
                <td data-label="Data">{dataBR(x.criado_em)}</td>
                <td data-label="Movimento">{MOTIVOS[x.motivo] ?? x.tipo}</td>
                <td data-label="Pontos" className={x.pontos < 0 ? "fid-neg" : "fid-pos"}>{pts(x.pontos)}</td>
                <td data-label="Detalhe">
                  {x.observacao}
                  {x.expira_em && <small> · vence em {fmtDiaISO(x.expira_em)}</small>}
                  {x.vale_codigo && (
                    <small> · vale <Link to="/vendas/vales">{x.vale_codigo}</Link></small>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : (
        <p className="muted">Este cliente ainda não tem pontos. Eles são creditados quando uma venda com o cliente é concretizada, se o programa estiver ativado na loja.</p>
      )}
      {m.total > m.per_page && (
        <div className="mk-fields">
          <button className="btn" type="button" disabled={pagina <= 1} onClick={() => setPagina(pagina - 1)}>Anterior</button>
          <span>Página {pagina}</span>
          <button className="btn" type="button" disabled={pagina * m.per_page >= m.total} onClick={() => setPagina(pagina + 1)}>Próxima</button>
        </div>
      )}
    </div>
  );
}
