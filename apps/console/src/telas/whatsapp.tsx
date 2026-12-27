import { get } from "../api";
import { dataHora, diaCurto, num, relativo } from "../format";
import type { WhatsAppOperacao } from "../tipos";
import { Card, Chip, Estado, Grafico, Kpi, useCarga, type Tom } from "../ui";

const SIT: Record<string, { tom: Tom; texto: string }> = {
  conectado: { tom: "ok", texto: "Conectado" },
  conectando: { tom: "warn", texto: "Conectando" },
  desconectado: { tom: "bad", texto: "Desconectado" },
  desconhecido: { tom: "", texto: "Sem informação" },
};
const ESTADO_TXT: Record<string, string> = { open: "conectado", connecting: "conectando", close: "desconectado", desconhecido: "sem informação" };

export function WhatsAppTela() {
  const c = useCarga(() => get<WhatsAppOperacao>("/plataforma/whatsapp-operacao"), [], 60_000);
  return (
    <section className="scr" aria-labelledby="h-wa">
      <div className="page-head"><div><div className="eyebrow">WA-03 · número único da plataforma</div><h1 id="h-wa">WhatsApp</h1></div></div>
      <Estado c={c} linhas={6}>{(w) => <Corpo w={w} />}</Estado>
    </section>
  );
}

function Corpo({ w }: { w: WhatsAppOperacao }) {
  const p = w.plataforma;
  const sit = SIT[p.situacao] ?? SIT.desconhecido;
  const t = w.total_periodo;
  const rot = w.dias.map((d) => diaCurto(d.dia));
  return (
    <>
      <div className="grid kpis">
        <Kpi rotulo="Estado do número" valor={<Chip tom={sit.tom}>{sit.texto}</Chip>} sub={p.desde ? `${p.em_queda ? "caiu " : "desde "}${relativo(p.desde)} · instância ${p.instancia}` : `instância ${p.instancia} · nenhum evento recebido ainda`} />
        <Kpi rotulo="Códigos enviados hoje" valor={num(w.hoje.codigos_whatsapp + w.hoje.codigos_email)} sub={`${num(w.hoje.codigos_whatsapp)} por WhatsApp · ${num(w.hoje.codigos_email)} por e-mail`} />
        <Kpi rotulo="Falhas de envio hoje" valor={num(w.hoje.falhas)} sub={`${num(t.falhas)} em 14 dias`} />
        <Kpi rotulo="Mensagens recebidas hoje" valor={num(w.hoje.recebidas)} sub={`${num(w.hoje.respondidas)} respondidas pelo Assistente`} />
      </div>
      <div className="grid">
        <Card classe="s7" titulo="Mensagens por dia" sub="14 dias · Assistente do WhatsApp">
          <div className="legend"><span><i style={{ background: "var(--c1)" }} />Recebidas</span><span><i style={{ background: "var(--c3)" }} />Respondidas</span></div>
          <Grafico tipo="bar" altura={190} rotulos={rot} series={[{ nome: "Recebidas", cor: "--c1", v: w.dias.map((d) => d.recebidas) }, { nome: "Respondidas", cor: "--c3", v: w.dias.map((d) => d.respondidas) }]} />
        </Card>
        <Card classe="s5" titulo="Códigos por dia" sub="14 dias · enviados e falhas">
          <div className="legend"><span><i style={{ background: "var(--c1)" }} />WhatsApp</span><span><i style={{ background: "var(--c3)" }} />E-mail</span><span><i style={{ background: "var(--danger)" }} />Falhas</span></div>
          <Grafico tipo="stack" altura={190} rotulos={rot} series={[
            { nome: "WhatsApp", cor: "--c1", v: w.dias.map((d) => d.codigos_whatsapp) },
            { nome: "E-mail", cor: "--c3", v: w.dias.map((d) => d.codigos_email) },
            { nome: "Falhas", cor: "--danger", v: w.dias.map((d) => d.falhas) },
          ]} />
        </Card>
      </div>
      <div className="grid">
        <Card classe="s4" titulo="Códigos por finalidade" sub="14 dias">
          <dl className="kv">
            <dt>Recuperar a senha</dt><dd>{num(t.recuperacao)}</dd>
            <dt>Segundo fator (entrada)</dt><dd>{num(t.segundo_fator)}</dd>
            <dt>Confirmar o celular</dt><dd>{num(t.confirmacao)}</dd>
            <dt>Falhas</dt><dd>{num(t.falhas)}</dd>
          </dl>
          <p className="hint">Falha no WhatsApp: o mesmo código é enviado por e-mail. Os registros de envio são excluídos após {w.retencao_dias > 0 ? `${w.retencao_dias} dias` : "—  (expurgo desativado)"}.</p>
        </Card>
        <Card classe="s4" titulo="Assistente do WhatsApp" sub="14 dias">
          <dl className="kv">
            <dt>Recebidas</dt><dd>{num(t.recebidas)}</dd>
            <dt>Respondidas</dt><dd>{num(t.respondidas)}</dd>
            <dt>Com erro</dt><dd>{num(t.erros_assistente)}</dd>
          </dl>
          <p className="hint">Contagem das mensagens processadas de todas as empresas; o conteúdo não é armazenado.</p>
        </Card>
        <Card classe="s4" titulo="Últimas mudanças de estado">
          {w.transicoes.length === 0 ? <p className="note">Nenhuma mudança registrada ainda.</p> : (
            <ul className="list">{w.transicoes.map((x, i) => (
              <li className="li" key={i}><div className="mid"><b>{x.instancia}: {ESTADO_TXT[x.de] ?? x.de} → {ESTADO_TXT[x.para] ?? x.para}</b><span>{dataHora(x.em)}</span></div></li>
            ))}</ul>
          )}
        </Card>
      </div>
    </>
  );
}
