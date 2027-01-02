import { useState } from "react";
import { msgErro, get, put } from "../api";
import { bps, bytes, data, dataHora, dec, diaMes, hora, num, pct } from "../format";
import type { Vencimento } from "../tipos";
import { Camada, Card, Chip, Estado, Grafico, Kpi, Meter, tomDe, useCarga, useToast, Vazio } from "../ui";
import type { EspacoServidor, Periodo, VPSDetalhada } from "./vps.tipos";
import "./vps.css";
import { useAcesso } from "../acesso";

const PERIODOS: { id: Periodo; nome: string; frase: string }[] = [
  { id: "24h", nome: "24 horas", frase: "últimas 24 horas" },
  { id: "7d", nome: "7 dias", frase: "últimos 7 dias" },
  { id: "90d", nome: "90 dias", frase: "últimos 90 dias" },
];
const periodoDoEndereco = (): Periodo => {
  const p = new URLSearchParams(location.hash.split("?")[1] ?? "").get("periodo");
  return PERIODOS.some((x) => x.id === p) ? (p as Periodo) : "24h";
};

export function VPSTela() {
  const [periodo, setPeriodo] = useState(periodoDoEndereco);
  const c = useCarga(() => get<VPSDetalhada>(`/plataforma/vps?periodo=${periodo}`), [periodo], 60_000);
  function escolher(p: Periodo) {
    history.replaceState(null, "", p === "24h" ? "#vps" : `#vps?periodo=${p}`);
    setPeriodo(p);
  }
  return (
    <section className="scr" aria-labelledby="h-vps">
      <div className="page-head">
        <div><div className="eyebrow">VPS compartilhada com a LUXUS</div><h1 id="h-vps">VPS e serviços</h1></div>
        <div className="actions">{c.dados?.alertas.some((a) => a.nivel === "critico") ? <Chip tom="bad">Atenção imediata</Chip> : c.dados?.alertas.length ? <Chip tom="warn">Atenção: {c.dados.alertas[0].titulo}</Chip> : null}</div>
      </div>
      <Estado c={c} linhas={6}>{(v) => <Corpo v={v} periodo={periodo} escolher={escolher} carregando={c.carregando} aoSalvar={c.recarregar} />}</Estado>
    </section>
  );
}

function diasTxt(v: Vencimento) {
  if (v.dias == null) return <div className="days muted">—<small>sem data</small></div>;
  if (v.dias < 0) return <div className="days" style={{ color: "var(--danger)" }}>vencido</div>;
  return <div className="days" style={v.dias <= 30 ? { color: "var(--warning)" } : undefined}>{v.dias}<small>{v.dias === 1 ? "dia" : "dias"}</small></div>;
}

const NOMES_ESPACO: Record<EspacoServidor["chave"], string> = { banco: "Banco de dados", arquivos: "Arquivos enviados", backups: "Backups locais", demais: "Demais arquivos do servidor" };
const CORES_ESPACO: Record<EspacoServidor["chave"], string> = { banco: "--c1", arquivos: "--c3", backups: "--c4", demais: "--c2" };

const SEM_LEITURA: Partial<Record<EspacoServidor["chave"], string>> = {
  arquivos: "Há pastas sem permissão de leitura para a API.",
  backups: "Há pastas de backup sem permissão de leitura para a API, como a das cópias dos arquivos enviados. O espaço delas aparece em «Demais arquivos do servidor».",
};

function valorEspaco(e: EspacoServidor): string {
  if (e.estado === "nao_configurado") return "Não configurado";
  if (e.estado === "externo") return "Armazenados fora do servidor";
  if (e.bytes == null) return "Indisponível";
  return (e.estado === "parcial" ? "Pelo menos " : "") + bytes(e.bytes);
}

function Espaco({ itens, total }: { itens: EspacoServidor[]; total: number }) {
  const incompleto = itens.some((e) => e.estado !== "medido" && e.estado !== "externo");
  return (
    <>
      <h3 className="vps-sub">Espaço em disco</h3>
      <ul className="vps-espaco" aria-label="Espaço em disco por conteúdo">
        {itens.map((e) => (
          <li key={e.chave}>
            <div className="vps-linha"><span>{NOMES_ESPACO[e.chave]}</span><b>{valorEspaco(e)}</b></div>
            {e.bytes != null && total > 0 ? (
              <div className="meter" aria-hidden="true" style={{ ["--v" as string]: Math.min(1, e.bytes / total) }}><i style={{ background: `var(${CORES_ESPACO[e.chave]})` }} /></div>
            ) : null}
            {e.motivo ? <div className="note">{e.motivo === "limite" ? "A contagem parou no limite de tempo ou de quantidade." : SEM_LEITURA[e.chave]}</div> : null}
            {e.variavel ? <div className="note">Variável do servidor: <span className="mono">{e.variavel}</span></div> : null}
          </li>
        ))}
      </ul>
      {total > 0 && incompleto ? <p className="note" style={{ marginTop: 10 }}>«Demais arquivos do servidor» inclui o que não foi medido por completo.</p> : null}
    </>
  );
}

function Corpo({ v, periodo, escolher, carregando, aoSalvar }: { v: VPSDetalhada; periodo: Periodo; escolher: (p: Periodo) => void; carregando: boolean; aoSalvar: () => void }) {
  const { dono } = useAcesso();
  const a = v.agora;
  const [editando, setEditando] = useState(false);
  const discoPct = a.disco_total ? (a.disco_usado / a.disco_total) * 100 : 0;
  const memPct = a.mem_total ? (a.mem_usada / a.mem_total) * 100 : 0;
  const cargaPct = a.nucleos ? Math.min(100, (a.load1 / a.nucleos) * 100) : 0;
  const pico = v.pico_cpu;
  const frase = PERIODOS.find((p) => p.id === v.periodo)?.frase ?? "";
  // em 7 e 90 dias pode haver menos medidas que o período: a tela diz desde quando
  const desde = v.periodo !== "24h" && v.historico.length ? ` · primeira medida em ${data(v.historico[0].em)}` : "";
  const textoPico = !pico
    ? "Sem medidas no período"
    : pico.por_hora
      ? `Maior média de 1 hora nos ${frase}: ${pct(pico.pct)} em ${dataHora(pico.em)}`
      : `Pico ${v.periodo === "24h" ? "nas" : "nos"} ${frase}: ${pct(pico.pct)} em ${dataHora(pico.em)}`;
  // o rótulo do eixo segue o período da resposta: enquanto o novo período carrega, o gráfico ainda é o anterior
  const rotulo = (em: string) => (v.periodo === "24h" ? hora(em) : diaMes(em));
  const dias = v.disco_90_em_dias;
  return (
    <>
      {!a.disponivel ? (
        <div className="empty" style={{ marginBottom: 14 }}><b>Leitura da VPS indisponível</b><p>O console lê o /proc do host montado só para leitura (NITROUS_CONSOLE_PROC_DIR). Fora da produção, essa leitura fica desativada.</p></div>
      ) : (
        <div className="grid kpis">
          <Kpi rotulo="CPU" valor={dec(a.cpu_pct)} unidade="%" meter={{ v: a.cpu_pct }} sub={textoPico} />
          <Kpi rotulo="Memória" valor={bytes(a.mem_usada)} unidade={`de ${bytes(a.mem_total)} · ${pct(memPct)}`} meter={{ v: memPct }} />
          <Kpi rotulo="Disco" valor={bytes(a.disco_usado)} unidade={`de ${bytes(a.disco_total)} · ${pct(discoPct)}`} meter={{ v: discoPct, marca: 85 }} sub={dias ? `Previsão: atinge 90% em cerca de ${num(dias)} ${dias === 1 ? "dia" : "dias"}` : undefined} />
          <Kpi rotulo="Carga (load)" valor={dec(a.load1)} unidade={`/ ${a.nucleos} núcleos`} meter={{ v: cargaPct }} sub={`rede: ↓ ${bps(a.rede_rx_bps)} · ↑ ${bps(a.rede_tx_bps)}`} />
        </div>
      )}
      <div className="grid">
        <Card
          classe="s8 vps-grafico"
          titulo="CPU e memória"
          sub={frase + desde}
          acao={
            <div className="seg vps-periodo" role="group" aria-label="Período do gráfico">
              {PERIODOS.map((p) => <button key={p.id} type="button" aria-pressed={periodo === p.id} onClick={() => escolher(p.id)}>{p.nome}</button>)}
            </div>
          }
        >
          <div aria-busy={carregando}>
            {v.historico.length < 2 ? <p className="note">{v.periodo === "24h" ? "O histórico é exibido após alguns minutos de coleta." : "O histórico deste período é exibido após algumas horas de coleta."}</p> : (
              <Grafico tipo="line" altura={200} unidade="%" max={100} rotulos={v.historico.map((p) => rotulo(p.em))} series={[{ nome: "CPU", cor: "--c1", v: v.historico.map((p) => p.cpu_pct) }, { nome: "Memória", cor: "--c3", v: v.historico.map((p) => p.mem_pct) }]} />
            )}
            {!a.disponivel && pico ? <p className="note">{textoPico}</p> : null}
          </div>
        </Card>
        <Card classe="s4" titulo="Uso por núcleo">
          {a.nucleos_pct.length ? (
            <ul className="vps-nucleos">
              {a.nucleos_pct.map((u, i) => (
                <li key={i}>Núcleo {i + 1}: {pct(u)}<Meter rotulo={`Uso do núcleo ${i + 1}`} valor={u} /></li>
              ))}
            </ul>
          ) : <p className="note">Uso por núcleo indisponível sem a leitura da VPS.</p>}
          <Espaco itens={v.espaco} total={a.disponivel ? a.disco_usado : 0} />
        </Card>
      </div>
      <div className="grid">
        <Card classe="s12" titulo="Serviços" plano>
          {!v.conteineres_disponivel ? (
            <div style={{ padding: "0 16px 16px" }}>
              <Vazio
                titulo={v.conteineres_configurado ? "Lista de serviços indisponível" : "Lista de serviços não configurada"}
                texto={v.conteineres_configurado
                  ? "O proxy do Docker não respondeu. A lista é exibida novamente quando ele voltar a responder."
                  : "Falta configurar NITROUS_CONSOLE_DOCKER_URL, o endereço de um proxy do Docker somente leitura. Veja docs/PRODUCAO.md, «Console do dono»."}
              />
            </div>
          ) : v.conteineres.length === 0 ? (
            <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhum serviço informado" texto="O proxy do Docker respondeu sem contêineres." /></div>
          ) : (
            <div className="tw"><table className="tbl-cards vps-servicos">
              <thead><tr><th>Serviço</th><th>Situação</th><th>Versão</th><th>Tempo na situação atual</th><th>Detalhe</th></tr></thead>
              <tbody>{v.conteineres.map((k) => (
                <tr key={k.nome}><td><b>{k.nome}</b></td><td data-l="Situação"><Chip tom={tomDe(k.saude)}>{k.saude === "ok" ? "Saudável" : k.saude === "atencao" ? "Atenção" : "Parado"}</Chip></td><td data-l="Versão" className="mono">{k.versao || "—"}</td><td data-l="Tempo na situação atual">{k.ha || "Não informado"}</td><td data-l="Detalhe" className="muted">{k.situacao || "—"}</td></tr>
              ))}</tbody>
            </table></div>
          )}
          <p className="note" style={{ padding: "0 16px 14px" }}>Esta tela é somente de consulta: não há reinício de serviço, cópia do servidor nem limpeza de arquivos.</p>
        </Card>
      </div>
      <div className="grid">
        <Card classe="s6" titulo="Vencimentos" acao={dono ? <button className="btn sm" onClick={() => setEditando(true)}>Informar datas</button> : undefined}>
          {v.vencimentos.map((e) => (
            <div className="cd" key={e.chave}>
              <div className="mid"><b>{e.titulo}</b><span>{e.vence_em ? `${(e.dias ?? 0) < 0 ? "venceu" : "vence"} em ${data(e.vence_em)}` : e.detalhe}</span></div>
              {diasTxt(e)}
            </div>
          ))}
        </Card>
        <Card classe="s6" titulo="Versão em produção">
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

function Datas({ v, fechar, feito }: { v: VPSDetalhada; fechar: () => void; feito: () => void }) {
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
    <Camada aberta guardar tipo="modal" fechar={fechar} rotuloId="m-datas">
      <h2 id="m-datas">Datas de vencimento</h2>
      <p>O console não lê esses vencimentos automaticamente: informe as datas para receber o aviso antecipado.</p>
      <label className="field" style={{ marginBottom: 12 }}>Vencimento da VPS<input className="in" type="date" value={vps} onChange={(e) => setVps(e.target.value)} data-foco /></label>
      <label className="field" style={{ marginBottom: 12 }}>Vencimento do domínio<input className="in" type="date" value={dom} onChange={(e) => setDom(e.target.value)} /></label>
      <label className="field">Motivo (obrigatório)<textarea className="ta" maxLength={300} value={motivo} onChange={(e) => setMotivo(e.target.value)} placeholder="Ex.: renovação da VPS por mais 12 meses" /></label>
      {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : <div className="hint">A ação é registrada na auditoria.</div>}
      <div className="foot"><button className="btn" data-cancelar onClick={fechar}>Cancelar</button><button className="btn primary" disabled={ocupado} aria-busy={ocupado} onClick={salvar}>Salvar</button></div>
    </Camada>
  );
}
