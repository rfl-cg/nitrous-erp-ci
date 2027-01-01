import { get } from "../api";
import { data, num, relativo } from "../format";
import type { IntegracoesPlataforma } from "../tipos";
import { Card, Chip, Estado, Kpi, Vazio, useCarga, type Tom } from "../ui";

const TIPO: Record<string, string> = { canal: "Canal de venda", banco: "Banco por API", webhook: "Webhook", pagamento: "Pagamento" };
const CANAL: Record<string, string> = { mercadolivre: "Mercado Livre", shopee: "Shopee" };
const SITUACAO: Record<string, Tom> = { ok: "ok", atencao: "warn", critico: "bad" };
const ESTADO: Record<string, string> = { conectada: "Conectada", falhando: "Falhando", reconectar: "Reconectar", desligado: "Desativado", pausado: "Pausado", desativada: "Desativada" };

export function IntegracoesTela() {
  const c = useCarga(() => get<IntegracoesPlataforma>("/plataforma/integracoes"), [], 120_000);
  return (
    <section className="scr" aria-labelledby="h-int">
      <div className="page-head"><div><div className="eyebrow">CD-13 · integrações paradas causam perda de pedidos</div><h1 id="h-int">Integrações</h1></div></div>
      <Estado c={c} linhas={6}>{(i) => (
        <>
          <div className="grid kpis">
            <Kpi rotulo="Integrações" valor={num(i.total)} sub={`${num(i.conectadas)} funcionando`} />
            <Kpi rotulo="Com problema" valor={num(i.com_problema)} />
            <Kpi rotulo="Tokens vencendo" valor={num(i.tokens_vencendo)} sub="em até 15 dias" />
            <Kpi rotulo="Webhooks falhando" valor={num(i.webhooks_falhando)} />
          </div>
          <Card titulo="Por empresa" sub="problemas primeiro" plano>
            {i.itens.length === 0 ? <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhuma integração" texto="Nenhuma empresa conectou canal de venda, banco por API ou webhook." /></div> : (
              <div className="tw stack"><table className="tbl-cards">
                <thead><tr><th>Empresa</th><th>Integração</th><th>Estado</th><th>Vencimento</th><th>Última sincronização</th></tr></thead>
                <tbody>{i.itens.map((x, k) => (
                  <tr key={k}>
                    <td><b>{x.empresa}</b></td>
                    <td data-l="Integração">{TIPO[x.tipo]}<span className="sub">{x.tipo === "canal" ? CANAL[x.nome] ?? x.nome : x.tipo === "banco" ? "Banco " + x.nome : x.tipo === "pagamento" ? "Mercado Pago" : x.nome}</span></td>
                    <td data-l="Estado"><Chip tom={SITUACAO[x.situacao]}>{x.aviso ?? ESTADO[x.estado] ?? x.estado}</Chip></td>
                    <td data-l="Vencimento" className="x">{x.expira_em ? data(x.expira_em) : "—"}</td>
                    <td data-l="Última sincronização">{x.ultima_sync_em ? relativo(x.ultima_sync_em) : "—"}</td>
                  </tr>
                ))}</tbody>
              </table></div>
            )}
          </Card>
          <p className="note">{i.nota} O console mostra apenas o estado e as datas: nenhum token, segredo ou endereço de webhook.</p>
        </>
      )}</Estado>
    </section>
  );
}
