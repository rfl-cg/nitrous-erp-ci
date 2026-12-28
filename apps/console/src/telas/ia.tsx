import { get } from "../api";
import { data, dec, diaCurto, num, usd } from "../format";
import type { IAMensagens } from "../tipos";
import { Barra, Card, Chip, Estado, Grafico, Icone, Kpi, useCarga } from "../ui";

export function IATela() {
  const c = useCarga(() => get<IAMensagens>("/plataforma/ia-mensagens"), [], 120_000);
  return (
    <section className="scr" aria-labelledby="h-ia">
      <div className="page-head"><div><div className="eyebrow">CD-07 · custos variáveis conforme o uso</div><h1 id="h-ia">IA e mensagens</h1></div></div>
      <Estado c={c} linhas={6}>{(m) => <Corpo m={m} />}</Estado>
    </section>
  );
}

function Corpo({ m }: { m: IAMensagens }) {
  const e = m.email;
  const wa = m.whatsapp;
  const tg = m.telegram;
  const ds = m.deepseek;
  const cotaPct = e.cota_diaria ? (e.enviados_hoje / e.cota_diaria) * 100 : 0;
  const max = Math.max(m.teto_padrao_usd, ...m.por_empresa.map((x) => x.custo_usd), 0.01);
  return (
    <>
      <div className="grid kpis">
        <Kpi rotulo="Custo DeepSeek hoje" valor={usd(m.custo_hoje_usd)} sub={`média de 7 dias: ${usd(m.media_7_dias_usd)}`} />
        <Kpi rotulo="Saldo DeepSeek" valor={ds.disponivel && ds.saldo != null ? (ds.moeda === "USD" ? usd(ds.saldo) : `${ds.moeda} ${dec(ds.saldo)}`) : "—"} sub={ds.disponivel ? (ds.dias_restantes != null ? `suficiente para ~${ds.dias_restantes} dias no ritmo atual` : "saldo da conta") : ds.configurado ? "sem resposta da DeepSeek" : "chave da DeepSeek não configurada"} />
        <Kpi rotulo="E-mails hoje (Brevo)" valor={num(e.enviados_hoje)} sub={`cota diária ${num(e.cota_diaria)}`} meter={e.cota_diaria ? { v: cotaPct } : undefined} />
        <Kpi rotulo="WhatsApp hoje" valor={wa.configurado ? num(wa.enviadas_hoje) : "—"} sub={wa.configurado ? `${num(wa.falhas_hoje)} falhas · ${wa.conectado ? "conectado" : "DESCONECTADO"}` : "não configurado"} />
      </div>
      <div className="grid">
        <Card classe="s7" titulo="Custo de IA por empresa" sub={`hoje · teto ${usd(m.teto_padrao_usd)}/dia`}>
          {m.por_empresa.length === 0 ? <p className="note">Nenhuma empresa usou IA hoje.</p> : (
            <>
              <div className="legend"><span><i style={{ background: "var(--c3)" }} />Custo de hoje</span><span><i style={{ background: "var(--danger)" }} />No teto</span></div>
              {m.por_empresa.map((x) => <Barra key={x.empresa_id} rotulo={x.empresa} v={x.custo_usd} max={max} texto={usd(x.custo_usd)} cor={x.no_teto ? "c2" : "c3"} />)}
              <p className="hint">As empresas com barra laranja atingiram o teto diário e ficam sem o assistente até o dia seguinte.</p>
            </>
          )}
        </Card>
        <Card classe="s5" titulo="Custo por dia" sub="14 dias · US$">
          <Grafico tipo="bar" altura={170} rotulos={m.por_dia.map((d) => diaCurto(d.dia))} series={[{ nome: "US$", cor: "--c3", v: m.por_dia.map((d) => d.custo_usd) }]} />
        </Card>
      </div>
      <div className="grid">
        <Card classe="s4" titulo="E-mails (Brevo)">
          <dl className="kv">
            <dt>Enviados hoje</dt><dd>{num(e.enviados_hoje)}</dd>
            <dt>Da plataforma</dt><dd>{num(e.sistema)}</dd>
            <dt>Promoções</dt><dd>{num(e.promocao)}</dd>
            <dt>Cota restante</dt><dd>{num(e.restante)}</dd>
          </dl>
          <p className="hint">Entregas e devoluções constam no painel da Brevo; aqui, apenas a contagem do ERP.</p>
        </Card>
        <Card classe="s4" titulo="Empresas no teto de IA" sub="hoje" plano>
          {m.no_teto.length === 0 ? <div style={{ padding: "0 16px 16px" }}><div className="empty"><b>Nenhuma empresa no teto</b><p>Nenhuma empresa atingiu o limite diário de IA hoje.</p></div></div> : (
            <ul className="list">{m.no_teto.map((x) => (
              <li className="li" key={x.empresa_id}><span className="ico warn"><Icone nome="alert" tam={16} /></span><div className="mid"><b>{x.empresa}</b><span>{usd(x.custo_usd)} de {usd(x.teto_usd)} hoje</span></div></li>
            ))}</ul>
          )}
        </Card>
        <Card classe="s4" titulo="WhatsApp (Evolution)" acao={<Chip tom={!wa.configurado ? "" : wa.conectado ? "ok" : "bad"} apagado={!wa.configurado}>{!wa.configurado ? "Não configurado" : wa.conectado ? "Conectado" : "Desconectado"}</Chip>}>
          <dl className="kv"><dt>Enviadas hoje</dt><dd>{num(wa.enviadas_hoje)}</dd><dt>Falhas</dt><dd>{num(wa.falhas_hoje)}</dd><dt>Na fila</dt><dd>{num(wa.pendentes)}</dd></dl>
          <p className="hint">{wa.detalhe}</p>
        </Card>
        <Card classe="s4" titulo="Telegram" acao={<Chip tom={!tg.configurado ? "" : tg.conectado && tg.webhook_ok ? "ok" : "bad"} apagado={!tg.configurado}>{!tg.configurado ? "Sem bot da plataforma" : tg.conectado && tg.webhook_ok ? "Saudável" : "Com problema"}</Chip>}>
          <dl className="kv">
            <dt>Bot</dt><dd>{tg.bot || "—"}</dd>
            <dt>Equipe conectada</dt><dd>{num(tg.vinculos_equipe)}</dd>
            <dt>Clientes (com aceite)</dt><dd>{num(tg.vinculos_clientes)}</dd>
            <dt>Bots próprios</dt><dd>{num(tg.bots_proprios)}{tg.bots_com_erro ? ` · ${num(tg.bots_com_erro)} com erro` : ""}</dd>
            <dt>Enviadas hoje</dt><dd>{num(tg.enviadas_hoje)}</dd><dt>Falhas</dt><dd>{num(tg.falhas_hoje)}</dd><dt>Na fila</dt><dd>{num(tg.pendentes)}</dd>
          </dl>
          <p className="hint">{tg.detalhe}</p>
        </Card>
      </div>
      <p className="note">Dia de referência: {data(new Date().toISOString())} (horário de Brasília).</p>
    </>
  );
}
