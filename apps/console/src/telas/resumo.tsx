import { useEffect, useState } from "react";
import { get, post, put } from "../api";
import { dataHora, relativo } from "../format";
import type { EnviarResumoSaida, ResumoEstado } from "../tipos";
import { Card, Chip, Estado, Kpi, Vazio, useCarga, useToast, type Tom } from "../ui";
import { AlertasQuadros } from "./alertas";
import { ModalMotivo } from "./motivo";

const NIVEL: Record<string, Tom> = { critico: "bad", atencao: "warn", info: "info" };

export function ResumoTela() {
  const c = useCarga(() => get<ResumoEstado>("/plataforma/resumo"), [], 120_000);
  const toast = useToast();
  const [ativo, setAtivo] = useState(false);
  const [hora, setHora] = useState(8);
  const [alertas, setAlertas] = useState(true);
  const [modal, setModal] = useState<"salvar" | "enviar" | null>(null);
  useEffect(() => {
    if (c.dados) { setAtivo(c.dados.config.ativo); setHora(c.dados.config.hora); setAlertas(c.dados.config.alertas); }
  }, [c.dados]);
  return (
    <section className="scr" aria-labelledby="h-res">
      <div className="page-head"><div><h1 id="h-res">Alertas e resumo diário</h1></div></div>
      <AlertasQuadros />
      <Estado c={c} linhas={5}>{(r) => (
        <>
          <div className="grid kpis">
            <Kpi rotulo="Resumo diário" valor={r.config.ativo ? "Ativado" : "Desativado"} sub={r.config.ativo ? `todo dia às ${String(r.config.hora).padStart(2, "0")}h (Brasília)` : undefined} />
            <Kpi rotulo="Último resumo" valor={r.ultimo_envio_em ? relativo(r.ultimo_envio_em) : "—"} />
            <Kpi rotulo="Alertas imediatos" valor={r.config.alertas ? "Ativados" : "Desativados"} />
            <Kpi rotulo="E-mail" valor={r.email_ativo ? "Ativo" : "Não configurado"} />
          </div>
          <div className="grid">
            <Card classe="s5" titulo="Configuração" sub={`para ${r.destinatarios.join(", ")}`}>
              <div style={{ display: "grid", gap: 12 }}>
                <label style={{ display: "flex", gap: 8, alignItems: "center", minHeight: 36 }}><input type="checkbox" checked={ativo} onChange={(e) => setAtivo(e.target.checked)} />Enviar o resumo diariamente por e-mail</label>
                <label className="field">Hora do envio (horário de Brasília)
                  <select className="sel" value={hora} onChange={(e) => setHora(Number(e.target.value))}>{Array.from({ length: 24 }, (_, h) => <option key={h} value={h}>{String(h).padStart(2, "0")}:00</option>)}</select>
                </label>
                <label style={{ display: "flex", gap: 8, alignItems: "center", minHeight: 36 }}><input type="checkbox" checked={alertas} onChange={(e) => setAlertas(e.target.checked)} />Alertas imediatos: tela ou servidor com erro, VPS, disco, backup, certificados, WhatsApp e filas</label>
                <p className="note">{r.whatsapp}</p>
                <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
                  <button className="btn primary" onClick={() => setModal("salvar")}>Salvar configuração</button>
                  <button className="btn" onClick={() => setModal("enviar")} disabled={!r.email_ativo}>Enviar o resumo agora</button>
                </div>
              </div>
            </Card>
            <Card classe="s7" titulo="Alertas enviados" sub="alerta aberto é reenviado após 1, 3 e 7 dias; queda, a cada 6 h no 1º dia; erro do Sentry, uma única vez" plano>
              {r.alertas_recentes.length === 0 ? <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhum alerta enviado" texto="Os alertas críticos enviados por e-mail são registrados aqui." /></div> : (
                <ul className="list">{r.alertas_recentes.map((a, i) => (
                  <li className="li" key={i}>
                    <div className="mid"><b>{a.titulo}</b><span>{a.area} · {a.envios} envio(s) · último em {dataHora(a.ultimo_envio)}</span></div>
                    <Chip tom={a.resolvido_em ? "ok" : NIVEL[a.nivel]}>{a.resolvido_em ? "Resolvido" : a.nivel === "critico" ? "Crítico" : "Atenção"}</Chip>
                  </li>
                ))}</ul>
              )}
            </Card>
          </div>
          <p className="note">O resumo traz apenas os números do dia (cadastros, vendas, notas, erros, custo de IA, vencimentos e filas), sem dados dos clientes das empresas. A receita do SaaS será incluída quando a cobrança (P-03) existir.</p>
          {modal === "salvar" ? (
            <ModalMotivo id="m-res" titulo="Salvar configuração" botao="Salvar" fechar={() => setModal(null)}
              aoConfirmar={async (motivo) => {
                await put("/plataforma/resumo", { config: { ativo, hora, alertas }, motivo });
                toast("Configuração salva");
                setModal(null);
                c.recarregar();
              }} />
          ) : null}
          {modal === "enviar" ? (
            <ModalMotivo id="m-env" titulo="Enviar o resumo agora" botao="Enviar" fechar={() => setModal(null)} texto={`O resumo é enviado apenas para ${r.destinatarios.length > 1 ? "o seu e-mail" : r.destinatarios[0]}, para conferência do texto.`}
              aoConfirmar={async (motivo) => {
                const s = await post<EnviarResumoSaida>("/plataforma/resumo/envio", { motivo });
                toast(s.enviado ? `Resumo enviado para ${s.para}` : s.aviso ?? "Não foi enviado");
                setModal(null);
              }} />
          ) : null}
        </>
      )}</Estado>
    </section>
  );
}
