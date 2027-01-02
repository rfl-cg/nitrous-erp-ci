import { get } from "../api";
import { diaCurto, num, pct, relativo } from "../format";
import type { CofreChaves, SegurancaPlataforma } from "../tipos";
import { Card, Chip, Estado, Grafico, Icone, Kpi, Meter, useCarga } from "../ui";
import { ProtecaoSeguranca } from "./seguranca-protecao";

export function SegurancaTela() {
  const c = useCarga(() => get<SegurancaPlataforma>("/plataforma/seguranca"), [], 120_000);
  return (
    <section className="scr" aria-labelledby="h-seg">
      <div className="page-head"><div><div className="eyebrow">Ataques e proteção das contas</div><h1 id="h-seg">Segurança</h1></div></div>
      <Estado c={c} linhas={6}>{(s) => <Corpo s={s} />}</Estado>
      <ProtecaoSeguranca />
    </section>
  );
}

function Corpo({ s }: { s: SegurancaPlataforma }) {
  return (
    <>
      <div className="grid kpis">
        <Kpi rotulo="Avisos de senha incorreta (24 h)" valor={num(s.forca_bruta_24h)} sub={`${num(s.tentativas_24h)} tentativas somadas`} />
        <Kpi rotulo="Entradas bloqueadas (24 h)" valor={num(s.bloqueios_24h)} sub={`${num(s.bloqueios_7_dias)} em 7 dias`} />
        <Kpi rotulo="Usuários com 2º fator" valor={pct(s.adocao_2fa_pct)} sub={`${num(s.usuarios_2fa)} de ${num(s.usuarios_ativos)}`} meter={{ v: s.adocao_2fa_pct, tom: s.adocao_2fa_pct >= 50 ? "ok" : "warn" }} />
        <Kpi rotulo="Sessões ativas" valor={num(s.sessoes_ativas)} sub={`${num(s.empresas_sem_2fa)} empresa(s) sem usuários com 2º fator`} />
      </div>
      <div className="grid">
        <Card classe="s7" titulo="Avisos de ataque por dia" sub="14 dias">
          <Grafico tipo="stack" altura={180} rotulos={s.por_dia.map((d) => diaCurto(d.dia))} series={[
            { nome: "Senhas incorretas", cor: "--c1", v: s.por_dia.map((d) => d.forca_bruta) },
            { nome: "Bloqueios", cor: "--c2", v: s.por_dia.map((d) => d.bloqueios) },
            { nome: "Varreduras", cor: "--c3", v: s.por_dia.map((d) => d.varreduras) },
          ]} />
          <div className="legend" style={{ marginTop: 8 }}><span><i style={{ background: "var(--c1)" }} />Senhas incorretas</span><span><i style={{ background: "var(--c2)" }} />Bloqueios</span><span><i style={{ background: "var(--c3)" }} />Varreduras</span></div>
        </Card>
        <Card classe="s5" titulo="Redes suspeitas" sub="7 dias · só a rede, sem o IP inteiro" plano>
          {s.redes_suspeitas.length === 0 ? <div style={{ padding: "0 16px 16px" }}><div className="empty"><b>Nenhuma rede suspeita</b><p>Nenhum aviso de ataque nos últimos 7 dias.</p></div></div> : (
            <ul className="list">{s.redes_suspeitas.map((r) => (
              <li className="li" key={r.rede}><span className="ico bad"><Icone nome="shield" tam={16} /></span><div className="mid"><b className="mono">{r.rede}</b><span>{r.alertas} aviso(s) em {r.empresas} empresa(s) · {relativo(r.ultima_em)}</span></div></li>
            ))}</ul>
          )}
        </Card>
      </div>
      <div className="grid">
        <Card classe="s7" titulo="Empresas" sub="mais avisos de ataque; sem avisos, menor adoção do 2º fator" plano>
          {s.empresas.length === 0 ? <div style={{ padding: "0 16px 16px" }}><div className="empty"><b>Sem empresas</b><p>Nenhuma empresa ativa ou em teste.</p></div></div> : (
            <div className="tw stack"><table className="tbl-cards">
              <thead><tr><th>Empresa</th><th className="r">Avisos (7 dias)</th><th className="r">2º fator</th><th className="r">Sessões</th></tr></thead>
              <tbody>{s.empresas.map((e) => (
                <tr key={e.empresa_id}>
                  <td><b>{e.empresa}</b></td>
                  <td data-l="Avisos (7 dias)" className="r num">{e.alertas_7_dias ? <Chip tom="warn">{e.alertas_7_dias}</Chip> : 0}</td>
                  <td data-l="2º fator" className="r num">{e.usuarios_2fa} / {e.usuarios}</td>
                  <td data-l="Sessões" className="r num x">{e.sessoes_ativas}</td>
                </tr>
              ))}</tbody>
            </table></div>
          )}
        </Card>
        <Card classe="s5" titulo="Varreduras e WAF">
          <dl className="kv">
            <dt>Varreduras da CI (Trivy, Gitleaks, ZAP)</dt><dd><Chip apagado>Sem integração</Chip></dd>
            <dt>Eventos do WAF (Cloudflare)</dt><dd><Chip apagado>Não configurado</Chip></dd>
            <dt>Códigos de 2º fator incorretos (24 h)</dt><dd>{num(s.falhas_2fa_24h)}</dd>
            <dt>Varreduras de rotas (24 h)</dt><dd>{num(s.varreduras_24h)}</dd>
          </dl>
          <p className="hint">{s.varreduras_ci.detalhe} {s.waf_cloudflare.detalhe}</p>
          <Meter rotulo="Adoção do 2º fator" valor={s.adocao_2fa_pct} tom={s.adocao_2fa_pct >= 50 ? "ok" : "warn"} />
        </Card>
      </div>
      <div className="grid">
        <CartaoCofre c={s.cofre} />
      </div>
    </>
  );
}

/** SEG-16: quantos segredos ainda estão em chave anterior. A chave antiga só sai do ambiente quando chega a zero. */
function CartaoCofre({ c }: { c: CofreChaves }) {
  const ids = Object.keys(c.por_chave).sort((a, b) => Number(a) - Number(b));
  const tom = c.chaves_ausentes.length > 0 ? "bad" : c.em_chave_anterior > 0 ? "warn" : "ok";
  return (
    <Card classe="s12" titulo="Chave do cofre" sub="certificados, senhas, CSC e tokens armazenados de forma cifrada">
      {!c.disponivel ? <p className="hint">{c.detalhe}</p> : (
        <>
          <dl className="kv">
            <dt>Chave de cifragem atual</dt><dd>id {c.chave_atual}</dd>
            <dt>Segredos armazenados</dt><dd>{num(c.total)}</dd>
            <dt>Ainda em chave anterior</dt><dd><Chip tom={tom}>{num(c.em_chave_anterior)}</Chip></dd>
            {ids.map((id) => <div key={id} style={{ display: "contents" }}><dt>Na chave id {id}{Number(id) === c.chave_atual ? " (atual)" : ""}</dt><dd>{num(c.por_chave[id])}</dd></div>)}
            {c.chaves_ausentes.length > 0 && <><dt>Chaves em uso ausentes no ambiente</dt><dd><Chip tom="bad">{c.chaves_ausentes.join(", ")}</Chip></dd></>}
          </dl>
          <p className="hint">{c.detalhe}</p>
        </>
      )}
    </Card>
  );
}
