import { useState } from "react";
import { msgErro, get, put } from "../api";
import { bps, bytes, data, dec, hora, num, pct } from "../format";
import type { Vencimento, VPS } from "../tipos";
import { Camada, Card, Chip, Estado, Grafico, Kpi, tomDe, useCarga, useToast } from "../ui";

export function VPSTela() {
  const c = useCarga(() => get<VPS>("/plataforma/vps"), [], 60_000);
  return (
    <section className="scr" aria-labelledby="h-vps">
      <div className="page-head">
        <div><div className="eyebrow">CD-03 · VPS compartilhada com a LUXUS</div><h1 id="h-vps">VPS e serviços</h1></div>
        <div className="actions">{c.dados?.alertas.some((a) => a.nivel === "critico") ? <Chip tom="bad">Atenção imediata</Chip> : c.dados?.alertas.length ? <Chip tom="warn">Atenção: {c.dados.alertas[0].titulo}</Chip> : null}</div>
      </div>
      <Estado c={c} linhas={6}>{(v) => <Corpo v={v} aoSalvar={c.recarregar} />}</Estado>
    </section>
  );
}

function diasTxt(v: Vencimento) {
  if (v.dias == null) return <div className="days muted">—<small>sem data</small></div>;
  if (v.dias < 0) return <div className="days" style={{ color: "var(--danger)" }}>vencido</div>;
  return <div className="days" style={v.dias <= 30 ? { color: "var(--warning)" } : undefined}>{v.dias}<small>{v.dias === 1 ? "dia" : "dias"}</small></div>;
}

function Corpo({ v, aoSalvar }: { v: VPS; aoSalvar: () => void }) {
  const a = v.agora;
  const [editando, setEditando] = useState(false);
  const discoPct = a.disco_total ? (a.disco_usado / a.disco_total) * 100 : 0;
  const memPct = a.mem_total ? (a.mem_usada / a.mem_total) * 100 : 0;
  const cargaPct = a.nucleos ? Math.min(100, (a.load1 / a.nucleos) * 100) : 0;
  return (
    <>
      {!a.disponivel ? (
        <div className="empty" style={{ marginBottom: 14 }}><b>Leitura da VPS indisponível</b><p>O console lê o /proc do host montado só para leitura (NITROUS_CONSOLE_PROC_DIR). Fora da produção, essa leitura fica desativada.</p></div>
      ) : (
        <div className="grid kpis">
          <Kpi rotulo="CPU" valor={dec(a.cpu_pct)} unidade="%" meter={{ v: a.cpu_pct }} sub={`pico de ${pct(v.cpu_pico_24h_pct)} nas últimas 24 h`} />
          <Kpi rotulo="Memória" valor={bytes(a.mem_usada)} unidade={`de ${bytes(a.mem_total)} · ${pct(memPct)}`} meter={{ v: memPct }} />
          <Kpi rotulo="Disco" valor={bytes(a.disco_usado)} unidade={`de ${bytes(a.disco_total)} · ${pct(discoPct)}`} meter={{ v: discoPct, marca: 85 }} />
          <Kpi rotulo="Carga (load)" valor={dec(a.load1)} unidade={`/ ${a.nucleos} núcleos`} meter={{ v: cargaPct }} sub={`rede: ↓ ${bps(a.rede_rx_bps)} · ↑ ${bps(a.rede_tx_bps)}`} />
        </div>
      )}
      <div className="grid">
        <Card classe="s8" titulo="CPU e memória" sub="últimas 24 horas">
          {v.serie_24h.length < 2 ? <p className="note">O histórico é exibido após alguns minutos de coleta.</p> : (
            <Grafico tipo="line" altura={200} unidade="%" max={100} rotulos={v.serie_24h.map((p) => hora(p.em))} series={[{ nome: "CPU", cor: "--c1", v: v.serie_24h.map((p) => p.cpu_pct) }, { nome: "Memória", cor: "--c3", v: v.serie_24h.map((p) => p.mem_pct) }]} />
          )}
        </Card>
        <Card classe="s4" titulo="Vencimentos" acao={<button className="btn sm" onClick={() => setEditando(true)}>Informar datas</button>}>
          {v.vencimentos.map((e) => (
            <div className="cd" key={e.chave}>
              <div className="mid"><b>{e.titulo}</b><span>{e.vence_em ? `${(e.dias ?? 0) < 0 ? "venceu" : "vence"} em ${data(e.vence_em)}` : e.detalhe}</span></div>
              {diasTxt(e)}
            </div>
          ))}
        </Card>
      </div>
      <div className="grid">
        <Card classe="s8" titulo="Contêineres" plano>
          {!v.conteineres_disponivel ? (
            <div style={{ padding: "0 16px 16px" }}><div className="empty"><b>Contêineres indisponíveis</b><p>A lista de contêineres é opcional e fica desativada por padrão: depende de um proxy do Docker somente leitura. Veja docs/PRODUCAO.md, «Console do dono».</p></div></div>
          ) : (
            <div className="tw"><table>
              <thead><tr><th>Serviço</th><th>Estado</th><th>Versão</th><th>Detalhe</th></tr></thead>
              <tbody>{v.conteineres.map((k) => (
                <tr key={k.nome}><td><b>{k.nome}</b></td><td><Chip tom={tomDe(k.saude)}>{k.saude === "ok" ? "Saudável" : k.saude === "atencao" ? "Atenção" : "Parado"}</Chip></td><td className="mono">{k.versao || "—"}</td><td className="muted">{k.situacao}</td></tr>
              ))}</tbody>
            </table></div>
          )}
        </Card>
        <Card classe="s4" titulo="Versão em produção">
          <dl className="kv">
            <dt>Versão</dt><dd className="mono">{v.producao.commit || "dev"}</dd>
            <dt>No ar desde</dt><dd>{data(v.producao.subiu_em)} {hora(v.producao.subiu_em)}</dd>
            <dt>Última migration</dt><dd className="mono">{v.producao.ultima_migration || "—"}</dd>
            {v.producao.migration_aplicada_em ? <><dt>Aplicada em</dt><dd>{data(v.producao.migration_aplicada_em)}</dd></> : null}
            {a.disponivel ? <><dt>VPS ativa há</dt><dd>{num(a.uptime_seg / 86400)} dias</dd></> : null}
          </dl>
        </Card>
      </div>
      {editando ? <Datas v={v} fechar={() => setEditando(false)} feito={() => { setEditando(false); aoSalvar(); }} /> : null}
    </>
  );
}

function Datas({ v, fechar, feito }: { v: VPS; fechar: () => void; feito: () => void }) {
  const toast = useToast();
  const inicial = (k: string) => (v.vencimentos.find((e) => e.chave === k)?.vence_em ?? "").slice(0, 10);
  const [vps, setVps] = useState(inicial("vps"));
  const [dom, setDom] = useState(inicial("dominio"));
  const [motivo, setMotivo] = useState("");
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  async function salvar() {
    if (motivo.trim().length < 10) return setErro("Informe o motivo com pelo menos 10 caracteres.");
    setOcupado(true);
    try {
      await put("/plataforma/vencimentos", { vps_vence_em: vps, dominio_vence_em: dom, motivo: motivo.trim() });
      toast("Datas salvas");
      feito();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível salvar."));
    } finally {
      setOcupado(false);
    }
  }
  return (
    <Camada aberta tipo="modal" fechar={fechar} rotuloId="m-datas">
      <h2 id="m-datas">Datas de vencimento</h2>
      <p>O console não lê esses vencimentos automaticamente: informe as datas para receber o aviso antecipado.</p>
      <label className="field" style={{ marginBottom: 12 }}>Vencimento da VPS<input className="in" type="date" value={vps} onChange={(e) => setVps(e.target.value)} data-foco /></label>
      <label className="field" style={{ marginBottom: 12 }}>Vencimento do domínio<input className="in" type="date" value={dom} onChange={(e) => setDom(e.target.value)} /></label>
      <label className="field">Motivo (obrigatório)<textarea className="ta" maxLength={300} value={motivo} onChange={(e) => setMotivo(e.target.value)} placeholder="Ex.: renovação da VPS por mais 12 meses" /></label>
      {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : <div className="hint">A ação é registrada na auditoria.</div>}
      <div className="foot"><button className="btn" onClick={fechar}>Cancelar</button><button className="btn primary" disabled={ocupado} aria-busy={ocupado} onClick={salvar}>Salvar</button></div>
    </Camada>
  );
}
