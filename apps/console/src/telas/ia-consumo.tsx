// CD-41: gasto com IA no mês, tetos e desligamentos. O que o servidor não informa aparece como «Não informado» ou «—», nunca zero.
import { useState } from "react";
import { parseNum } from "@nitrous/numeros";
import { ApiError, msgErro, put } from "../api";
import { diaCurto, mesAno, num, paraCampo, usd, usdFino } from "../format";
import { Card, Grafico, Kpi, useToast, Vazio, type Carga } from "../ui";
import { ModalMotivo } from "./motivo";
import type { IAConsumo, IAEmpresaMes, IAFuncao, IALimiteGeral } from "./ia.tipos";
import "./ia.css";

// Cor por função, fixa (a cor segue a função, não a posição no mês); as demais entram juntas em «Outras funções».
const SERIES = [
  { codigo: "assistente", nome: "Assistente", cor: "--c1" },
  { codigo: "atendimento", nome: "Atendimento no WhatsApp", cor: "--c2" },
  { codigo: "ler_pedido", nome: "Leitura de pedido", cor: "--c3" },
  { codigo: "", nome: "Outras funções", cor: "--c-other" },
];

type Acao =
  | { tipo: "teto" }
  | { tipo: "funcao"; funcao: IAFuncao }
  | { tipo: "tudo" }
  | { tipo: "empresa"; empresa: IAEmpresaMes };

/** Texto digitado em um campo de valor: vazio = sem teto; `undefined` = inválido. */
function valorDe(texto: string): number | null | undefined {
  if (!texto.trim()) return null;
  const v = parseNum(texto);
  return Number.isFinite(v) && v >= 0 && v <= 1_000_000 ? v : undefined;
}

export function IAConsumoBloco({ c }: { c: Carga<IAConsumo> & { dados: IAConsumo } }) {
  const m = c.dados;
  const l = m.limites;
  const toast = useToast();
  // `limites` é a foto tirada ao abrir: a recarga automática nunca muda a pergunta nem a versão que a pessoa está confirmando
  const [acao, setAcao] = useState<(Acao & { limites: IALimiteGeral }) | null>(null);
  const [alterado, setAlterado] = useState("");
  const [todas, setTodas] = useState(false);
  const [valor, setValor] = useState("");
  const abrir = (a: Acao) => {
    const atual = a.tipo === "teto" ? l.teto_mensal_usd : a.tipo === "empresa" ? a.empresa.teto_sistema_usd : undefined;
    setValor(atual == null ? "" : paraCampo(atual));
    setAlterado("");
    setAcao({ ...a, limites: l });
  };
  async function salvar(caminho: string, corpo: object, aviso: string) {
    try {
      await put<IAConsumo>(caminho, corpo);
    } catch (e) {
      c.recarregar(); // outra tela pode ter alterado: o quadro volta ao que vale hoje
      if (!(e instanceof ApiError && e.status === 409)) throw e;
      setAcao(null); // a pessoa revê os valores atuais e decide de novo
      setAlterado(msgErro(e, "Estes limites foram alterados em outra tela."));
      return;
    }
    setAcao(null);
    toast(aviso);
    c.recarregar();
  }
  const geral = (base: IALimiteGeral, mudanca: Partial<IALimiteGeral>, motivo: string, aviso: string) =>
    salvar("/plataforma/ia-limites", { teto_mensal_usd: base.teto_mensal_usd, parada_total: base.parada_total, funcoes_paradas: base.funcoes_paradas, versao: base.versao, ...mudanca, motivo }, aviso);

  const empresas = todas ? m.empresas : m.empresas.filter((e) => e.mes_usd > 0 || e.teto_sistema_usd != null);
  const series = SERIES.map((s) => ({
    nome: s.nome,
    cor: s.cor,
    v: m.por_dia.map((d) =>
      s.codigo ? (d.funcoes[s.codigo] ?? 0) : Object.entries(d.funcoes).reduce((a, [k, v]) => (SERIES.some((x) => x.codigo === k) ? a : a + v), 0),
    ),
  }));
  const usado = l.teto_mensal_usd ? (m.gasto_mes_usd / l.teto_mensal_usd) * 100 : l.teto_mensal_usd === 0 ? 100 : 0;
  return (
    <>
      {l.parada_total ? <div className="err-box" role="status" style={{ marginBottom: 14 }}><span>Toda a IA está desativada em todas as empresas.</span></div> : null}
      {alterado ? <div className="err-box" role="alert" style={{ marginBottom: 14 }}><span>{alterado}</span></div> : null}
      <div className="grid kpis">
        <Kpi rotulo={`Gasto com IA em ${mesAno(m.mes)}`} valor={usdFino(m.gasto_mes_usd)}
          sub={m.previsao_usd != null ? `Previsão para o mês: ${usd(m.previsao_usd)}` : "Previsão disponível a partir do dia 3"} />
        <div className="card kpi s3 ia-kpi">
          <div className="kpi-l">Teto mensal de todas as empresas</div>
          <div className="kpi-v num">{l.teto_mensal_usd != null ? usd(l.teto_mensal_usd) : "Sem teto"}</div>
          {l.teto_mensal_usd != null ? <div className="kpi-s">{num(usado)}% utilizado no mês</div> : null}
          <button className="btn sm" onClick={() => abrir({ tipo: "teto" })}>Alterar teto mensal</button>
        </div>
        <Kpi rotulo="Custo médio por resposta da IA" valor={m.custo_resposta_usd != null ? usdFino(m.custo_resposta_usd) : "—"}
          sub={m.chamadas ? `${num(m.chamadas)} ${m.chamadas === 1 ? "resposta" : "respostas"} no mês` : "Nenhuma resposta no mês"} />
        <Kpi rotulo="Respostas aprovadas" valor={m.aprovadas_pct != null ? `${m.aprovadas_pct}%` : "—"}
          sub={m.avaliadas ? `${num(m.avaliadas)} ${m.avaliadas === 1 ? "avaliação" : "avaliações"} no mês` : "Nenhuma avaliação no mês"} />
      </div>

      <div className="grid">
        <Card classe="s8" titulo="Gasto diário por função" sub="14 dias · US$">
          <div className="legend">{SERIES.map((s) => <span key={s.nome}><i style={{ background: `var(${s.cor})` }} />{s.nome}</span>)}</div>
          {series.every((s) => s.v.every((v) => v === 0)) ? <Vazio titulo="Sem gasto nos últimos 14 dias" texto="Nenhuma função de IA registrou gasto no período." /> : (
            <>
              <Grafico tipo="stack" altura={190} rotulos={m.por_dia.map((d) => diaCurto(d.dia))} series={series} />
              <details className="ia-dias">
                <summary>Ver os valores por dia</summary>
                <ul className="list">{m.por_dia.map((d, i) => (
                  <li className="li" key={d.dia}><div className="mid"><b>{diaCurto(d.dia)} · {usdFino(series.reduce((a, s) => a + s.v[i], 0))}</b>
                    <span>{series.filter((s) => s.v[i] > 0).map((s) => `${s.nome}: ${usdFino(s.v[i])}`).join(" · ") || "Sem gasto"}</span></div></li>
                ))}</ul>
              </details>
            </>
          )}
        </Card>
        <Card classe="s4" titulo="Gasto por modelo no mês" plano>
          {m.modelos.length === 0 ? <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Sem gasto no mês" texto="Nenhum modelo de IA foi usado neste mês." /></div> : (
            <ul className="list">{m.modelos.map((x) => (
              <li className="li" key={x.modelo}><div className="mid ia-quebra"><b>{x.modelo || "Modelo não informado"}</b><span>{usdFino(x.mes_usd)} · {num(x.chamadas)} {x.chamadas === 1 ? "resposta" : "respostas"}</span></div></li>
            ))}</ul>
          )}
        </Card>
      </div>

      <div className="grid">
        <Card classe="s12" titulo="Funções de IA" sub="gasto no mês">
          {m.funcoes.map((f) => (
            <div className="row-sw" key={f.codigo}>
              <div className="mid">{f.nome}<span>{usdFino(f.mes_usd)} · {num(f.chamadas)} {f.chamadas === 1 ? "resposta" : "respostas"}{f.parada ? " · desativada" : ""}</span></div>
              {f.controlavel ? <button type="button" className="sw" role="switch" aria-checked={!f.parada} aria-label={`Função ativa: ${f.nome}`} onClick={() => abrir({ tipo: "funcao", funcao: f })} /> : null}
            </div>
          ))}
          <div className="ia-acoes">
            <button className={`btn sm ${l.parada_total ? "primary" : "danger"}`} onClick={() => abrir({ tipo: "tudo" })}>{l.parada_total ? "Reativar toda a IA" : "Parar toda a IA"}</button>
          </div>
        </Card>
        <Card classe="s12" titulo="Gasto por empresa no mês" plano
          acao={<button className="btn sm" aria-pressed={todas} onClick={() => setTodas(!todas)}>{todas ? "Mostrar só com gasto ou teto" : "Mostrar todas as empresas"}</button>}>
          {empresas.length === 0 ? <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhum gasto no mês" texto="Nenhuma empresa usou IA neste mês. Para definir um teto, mostre todas as empresas." /></div> : (
            <div className="tw stack"><table className="tbl-cards">
              <thead><tr><th>Empresa</th><th className="r">Gasto no mês</th><th className="r">Teto diário da empresa</th><th className="r">Teto diário do sistema</th><th className="r" aria-label="Ações" /></tr></thead>
              <tbody>{empresas.map((e) => (
                <tr key={e.empresa_id}>
                  <td className="ia-empresa"><b>{e.empresa}</b></td>
                  <td data-l="Gasto no mês" className="r num">{usdFino(e.mes_usd)}</td>
                  <td data-l="Teto diário da empresa" className="r num">{usd(e.teto_empresa_usd)}</td>
                  <td data-l="Teto diário do sistema" className="r num">{e.teto_sistema_usd != null ? usd(e.teto_sistema_usd) : "Sem teto"}</td>
                  <td className="r"><button className="btn sm" aria-label={`Alterar teto do sistema: ${e.empresa}`} onClick={() => abrir({ tipo: "empresa", empresa: e })}>Alterar teto</button></td>
                </tr>
              ))}</tbody>
            </table></div>
          )}
        </Card>
      </div>
      {acao ? <Confirmacao acao={acao} limites={acao.limites} valor={valor} setValor={setValor} fechar={() => setAcao(null)} geral={geral} salvar={salvar} /> : null}
    </>
  );
}

function Confirmacao({ acao, limites, valor, setValor, fechar, geral, salvar }: {
  acao: Acao; limites: IALimiteGeral; valor: string; setValor: (v: string) => void; fechar: () => void;
  geral: (base: IALimiteGeral, mudanca: Partial<IALimiteGeral>, motivo: string, aviso: string) => Promise<void>;
  salvar: (caminho: string, corpo: object, aviso: string) => Promise<void>;
}) {
  const [invalido, setInvalido] = useState(false);
  const v = valorDe(valor);
  const campo = (rotulo: string) => (
    <label className="field">{rotulo}
      <input className="in" inputMode="decimal" autoComplete="off" data-foco value={valor} aria-invalid={invalido && v === undefined} onChange={(e) => setValor(e.target.value)} />
      <span className="hint">{invalido && v === undefined ? "Informe um valor de zero a 1.000.000,00." : "Em dólares. Deixe em branco para não ter teto; zero bloqueia o uso."}</span>
    </label>
  );
  const comum = { id: "ia-confirmar", fechar, valido: v !== undefined, aoInvalidar: () => setInvalido(true) };
  if (acao.tipo === "teto")
    return <ModalMotivo {...comum} titulo="Alterar teto mensal de IA" texto="Ao atingir o teto, a IA deixa de responder em todas as empresas até o mês seguinte." botao="Salvar teto" campos={campo("Teto mensal (US$)")}
      aoConfirmar={(motivo) => geral(limites, { teto_mensal_usd: v ?? undefined }, motivo, "Teto mensal salvo.")} />;
  if (acao.tipo === "empresa")
    return <ModalMotivo {...comum} titulo="Alterar teto diário do sistema" texto={<>{acao.empresa.empresa}. Vale o menor entre este teto e o da empresa ({usd(acao.empresa.teto_empresa_usd)}). A configuração da empresa não é alterada.</>} botao="Salvar teto" campos={campo("Teto diário (US$)")}
      aoConfirmar={(motivo) => salvar(`/plataforma/ia-limites/empresas/${acao.empresa.empresa_id}`, { teto_diario_usd: v ?? undefined, versao: acao.empresa.versao, motivo }, "Teto da empresa salvo.")} />;
  if (acao.tipo === "funcao") {
    const f = acao.funcao;
    const paradas = f.parada ? limites.funcoes_paradas.filter((x) => x !== f.codigo) : [...limites.funcoes_paradas, f.codigo];
    return <ModalMotivo id="ia-confirmar" fechar={fechar} perigo={!f.parada} titulo={`${f.parada ? "Ativar" : "Desativar"} a função ${f.nome}`}
      texto={f.parada ? (limites.parada_total ? "Toda a IA continua desativada até ser reativada." : "A função volta a responder em todas as empresas.") : "A função deixa de responder em todas as empresas."}
      botao={f.parada ? "Ativar função" : "Desativar função"} aoConfirmar={(motivo) => geral(limites, { funcoes_paradas: paradas }, motivo, f.parada ? "Função ativada." : "Função desativada.")} />;
  }
  const parar = !limites.parada_total;
  return <ModalMotivo id="ia-confirmar" fechar={fechar} perigo={parar} titulo={parar ? "Parar toda a IA" : "Reativar toda a IA"}
    texto={parar ? "O Assistente, o atendimento no WhatsApp, as leituras por foto ou PDF, a leitura de encartes, a transcrição de voz, o resumo diário e a sugestão de permissões deixam de usar IA em todas as empresas." : "As funções voltam a responder, exceto as desativadas uma a uma."}
    botao={parar ? "Parar toda a IA" : "Reativar toda a IA"} aoConfirmar={(motivo) => geral(limites, { parada_total: parar }, motivo, parar ? "Toda a IA foi desativada." : "IA reativada.")} />;
}
