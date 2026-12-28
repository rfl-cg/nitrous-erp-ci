import { useState } from "react";
import { get, post } from "../api";
import { data, dataHora, num } from "../format";
import type { AcessosConsole, EmpresasPagina, LGPDPlataforma, PedidoLGPD } from "../tipos";
import { Card, Chip, Estado, Kpi, Vazio, useCarga, useDebounce, useToast, type Tom } from "../ui";
import { ModalMotivo } from "./motivo";

const TIPO = { exportacao: "Exportação de dados", exclusao: "Exclusão de dados" };
const ESTADO: Record<PedidoLGPD["estado"], { rotulo: string; tom: Tom }> = { aberto: { rotulo: "Aberto", tom: "warn" }, em_andamento: { rotulo: "Em andamento", tom: "info" }, concluido: { rotulo: "Concluído", tom: "ok" }, recusado: { rotulo: "Recusado", tom: "" } };
const ROTULO: Record<string, string> = { "lgpd.registrar": "Pedido de LGPD registrado", "lgpd.andamento": "Pedido de LGPD atualizado", "nota.criar": "Nota interna criada", "nota.apagar": "Nota interna excluída", "fila.reprocessar": "Fila reprocessada" };

export function LGPDTela() {
  const [dias, setDias] = useState(180);
  const [empresa, setEmpresa] = useState("");
  const c = useCarga(() => get<LGPDPlataforma>(`/plataforma/lgpd?dias=${dias}`), [dias], 120_000);
  const acessos = useCarga(() => get<AcessosConsole>(`/plataforma/lgpd/acessos?dias=90&por_pagina=50${empresa ? `&empresa_id=${empresa}` : ""}`), [empresa]);
  const empresas = useCarga(() => get<EmpresasPagina>("/plataforma/empresas?por_pagina=200&ordem=nome"), []);
  const [novo, setNovo] = useState(false);
  const [mudar, setMudar] = useState<{ p: PedidoLGPD; estado: "em_andamento" | "concluido" | "recusado" } | null>(null);
  const toast = useToast();
  const recarregar = () => { c.recarregar(); acessos.recarregar(); };
  return (
    <section className="scr" aria-labelledby="h-lgpd">
      <div className="page-head">
        <div><div className="eyebrow">CD-20 · obrigação legal e proteção em caso de questionamento</div><h1 id="h-lgpd">LGPD e dados</h1></div>
        <div className="actions"><button className="btn primary" onClick={() => setNovo(true)}>Registrar pedido</button></div>
      </div>
      <Estado c={c} linhas={5}>{(l) => (
        <>
          <div className="grid kpis">
            <Kpi rotulo="Pedidos abertos" valor={num(l.abertos)} sub="exportação ou exclusão" />
            <Kpi rotulo="Fora do prazo" valor={num(l.vencidos)} sub="prazo de 15 dias" />
            <Kpi rotulo="Contas além da retenção" valor={num(l.retencao.length)} sub={`canceladas há mais de ${l.retencao_dias} dias`} />
          </div>
          <Card titulo="Pedidos das empresas" plano>
            {l.pedidos.length === 0 ? <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhum pedido registrado" texto="Registre aqui os pedidos de exportação ou exclusão de dados e acompanhe o prazo." /></div> : (
              <ul className="list">{l.pedidos.map((p) => (
                <li className="li" key={p.id} style={{ flexWrap: "wrap" }}>
                  <div className="mid"><b>{TIPO[p.tipo]} · {p.empresa}</b><span>Pedido de {p.solicitante} · prazo {data(p.prazo_em)}{p.resposta ? ` · ${p.resposta}` : ""}</span></div>
                  {p.vencido ? <Chip tom="bad">Fora do prazo</Chip> : null}
                  <Chip tom={ESTADO[p.estado].tom}>{ESTADO[p.estado].rotulo}</Chip>
                  {p.estado === "aberto" || p.estado === "em_andamento" ? (
                    <span style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                      {p.estado === "aberto" ? <button className="btn sm" aria-label={`Iniciar pedido de ${p.empresa}`} onClick={() => setMudar({ p, estado: "em_andamento" })}>Iniciar</button> : null}
                      <button className="btn sm" aria-label={`Concluir pedido de ${p.empresa}`} onClick={() => setMudar({ p, estado: "concluido" })}>Concluir</button>
                      <button className="btn sm danger" aria-label={`Recusar pedido de ${p.empresa}`} onClick={() => setMudar({ p, estado: "recusado" })}>Recusar</button>
                    </span>
                  ) : null}
                </li>
              ))}</ul>
            )}
          </Card>
          <Card titulo="Retenção" sub="contas canceladas além do prazo; nada é excluído automaticamente" plano acao={
            <select className="sel" aria-label="Retenção em dias" value={dias} onChange={(e) => setDias(Number(e.target.value))}>
              <option value={90}>90 dias</option><option value={180}>180 dias</option><option value={365}>365 dias</option><option value={730}>730 dias</option>
            </select>
          }>
            {l.retencao.length === 0 ? <Vazio titulo="Nenhuma conta além da retenção" texto={`Nenhuma conta foi cancelada há mais de ${l.retencao_dias} dias.`} /> : (
              <ul className="list">{l.retencao.map((e) => (
                <li className="li" key={e.empresa_id}><div className="mid"><b>{e.empresa}</b><span>Cancelada em {data(e.cancelada_em)} ({num(e.dias_cancelada)} dias)</span></div>{e.tem_pedido_aberto ? <Chip tom="warn">Pedido de exclusão aberto</Chip> : null}</li>
              ))}</ul>
            )}
          </Card>
          <p className="note">{l.nota}</p>
        </>
      )}</Estado>
      <Card titulo="Registro de acessos" sub="ações do proprietário no console sobre cada empresa nos últimos 90 dias" plano acao={
        <select className="sel" aria-label="Filtrar acessos por empresa" value={empresa} onChange={(e) => setEmpresa(e.target.value)}>
          <option value="">Todas as empresas</option>
          {(empresas.dados?.itens ?? []).map((e) => <option key={e.id} value={e.id}>{e.razao_social || e.nome}</option>)}
        </select>
      }>
        <Estado c={acessos} linhas={3}>{(a) => a.itens.length === 0 ? <Vazio titulo="Nenhum acesso registrado" texto="As ações sobre empresas feitas pelo console são registradas aqui." /> : (
          <div className="tw stack"><table className="tbl-cards">
            <thead><tr><th>Data e hora</th><th>Usuário</th><th>Ação</th><th>Empresa</th><th>Motivo</th></tr></thead>
            <tbody>{a.itens.map((r) => (
              <tr key={r.id}><td className="num">{dataHora(r.quando)}</td><td data-l="Usuário">{r.quem}</td><td data-l="Ação"><b>{ROTULO[r.acao] ?? r.acao}</b></td><td data-l="Empresa">{r.alvo || "—"}</td><td data-l="Motivo">{r.motivo || "—"}</td></tr>
            ))}</tbody>
          </table></div>
        )}</Estado>
      </Card>
      {novo ? <Registrar fechar={() => setNovo(false)} feito={() => { setNovo(false); recarregar(); toast("Pedido registrado"); }} /> : null}
      {mudar ? <Andamento alvo={mudar} fechar={() => setMudar(null)} feito={() => { setMudar(null); recarregar(); toast("Pedido atualizado"); }} /> : null}
    </section>
  );
}

function Registrar({ fechar, feito }: { fechar: () => void; feito: () => void }) {
  const [empresa, setEmpresa] = useState("");
  const [busca, setBusca] = useState("");
  const termo = useDebounce(busca.trim());
  const lista = useCarga(() => get<EmpresasPagina>(`/plataforma/empresas?por_pagina=50&ordem=nome&q=${encodeURIComponent(termo)}`), [termo]);
  const empresas = lista.dados?.itens ?? [];
  const [tipo, setTipo] = useState("exportacao");
  const [quem, setQuem] = useState("");
  return (
    <ModalMotivo id="m-lgpd" titulo="Registrar pedido de LGPD" botao="Registrar pedido" fechar={fechar} valido={!!empresa && quem.trim().length >= 3}
      texto="O prazo para responder é de 15 dias. Nenhum dado é exportado nem excluído por esta tela."
      campos={
        <>
          <label className="field">Buscar empresa<input className="in" type="search" data-foco placeholder="Nome, CNPJ ou cidade" value={busca} onChange={(e) => { setBusca(e.target.value); setEmpresa(""); }} /></label>
          <label className="field">Empresa<select className="sel" aria-label="Empresa" value={empresa} onChange={(e) => setEmpresa(e.target.value)}><option value="">Selecione a empresa</option>{empresas.map((e) => <option key={e.id} value={e.id}>{e.razao_social || e.nome}</option>)}</select></label>
          <label className="field">Tipo<select className="sel" value={tipo} onChange={(e) => setTipo(e.target.value)}><option value="exportacao">Exportação de dados</option><option value="exclusao">Exclusão de dados</option></select></label>
          <label className="field">Solicitante (nome ou função, sem CPF)<input className="in" maxLength={120} value={quem} onChange={(e) => setQuem(e.target.value)} /></label>
          <p className="note">Não informe CPF, telefone, e-mail pessoal nem outro dado pessoal aqui nem no motivo: o texto livre é armazenado e o motivo é registrado na auditoria.</p>
        </>
      }
      aoConfirmar={async (motivo) => { await post("/plataforma/lgpd/pedidos", { empresa_id: empresa, tipo, solicitante: quem.trim(), motivo }); feito(); }} />
  );
}

function Andamento({ alvo, fechar, feito }: { alvo: { p: PedidoLGPD; estado: "em_andamento" | "concluido" | "recusado" }; fechar: () => void; feito: () => void }) {
  const [resposta, setResposta] = useState("");
  const t = { em_andamento: "Iniciar pedido", concluido: "Concluir pedido", recusado: "Recusar pedido" }[alvo.estado];
  return (
    <ModalMotivo id="m-lgpd2" titulo={t} botao={t} perigo={alvo.estado === "recusado"} fechar={fechar} valido={alvo.estado !== "recusado" || resposta.trim().length >= 10}
      texto={`${TIPO[alvo.p.tipo]} de ${alvo.p.empresa}.`}
      campos={<label className="field">{alvo.estado === "recusado" ? "Motivo da recusa (obrigatório)" : "Resposta ao solicitante (opcional)"}<textarea className="ta" maxLength={600} value={resposta} onChange={(e) => setResposta(e.target.value)} /></label>}
      aoConfirmar={async (motivo) => { await post(`/plataforma/lgpd/pedidos/${alvo.p.id}/andamento`, { estado: alvo.estado, resposta: resposta.trim(), motivo }); feito(); }} />
  );
}
