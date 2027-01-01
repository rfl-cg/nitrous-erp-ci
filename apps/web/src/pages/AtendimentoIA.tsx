import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { NOMES_DIA_SEMANA_CURTO, ORDEM_ISO, capitalizar } from "../lib/datas";
import { msgErro } from "../lib/erro";
import { useLojas } from "../lib/listas-apoio";
import { OQUE } from "../lib/nomes-apoio";
import { numeroCasas } from "../lib/numeros";
import { api } from "../lib/session";
import { ErroApoio, ErroCarregar } from "../ui/ErroCarregar";
import { InputDecimal } from "../ui/InputDecimal";
import { Field, Input, InputInteiro, Select, Spinner, Switch, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { useMarcarSujo } from "./secoesNoCelular";

// CH-IA: respostas automáticas de IA aos clientes no WhatsApp. Desligado por padrão. A IA só consulta (preço, estoque, horário, pedidos do próprio
// cliente) e passa para uma pessoa o que não souber; toda resposta termina com «Resposta automática». O gasto divide o teto de IA da empresa.

export type ConfigIA = {
  ligado: boolean;
  horario_inicio: string;
  horario_fim: string;
  dias_semana: number[];
  tom: "amigavel" | "formal" | "objetivo";
  max_respostas_dia: number;
  teto_diario_usd: number;
  loja_id: string | null;
  horario_loja: string;
};
type Resposta = ConfigIA & { ia_disponivel: boolean; ia_empresa_ligada: boolean; canal_pronto: boolean; gasto_hoje_usd: number; respostas_hoje: number; encaminhadas_hoje: number };

// segunda a domingo; o servidor numera 1 = segunda … 7 = domingo
const DIAS = ORDEM_ISO.map((d) => ({ n: d === 0 ? 7 : d, nome: capitalizar(NOMES_DIA_SEMANA_CURTO[d]) }));
const TONS = [
  { value: "amigavel", label: "Amigável" },
  { value: "formal", label: "Formal" },
  { value: "objetivo", label: "Objetivo" },
];

function Formulario({ dados, onSalvo }: { dados: Resposta; onSalvo: () => void }) {
  const toast = useToast();
  const [c, setC] = useState<ConfigIA>(pick(dados));
  const lojas = useLojas();
  const mudou = JSON.stringify(c) !== JSON.stringify(pick(dados));
  useMarcarSujo(mudou);
  const horarioIncompleto = (c.horario_inicio === "") !== (c.horario_fim === "");

  const { executar: salvar, ocupado: salvando } = useAcaoUnica(async () => {
    try {
      await api.call(api.client.PUT("/atendimento-ia/config", { body: c }));
      toast("Respostas automáticas salvas.");
      onSalvo();
    } catch (e) {
      toast(msgErro(e, "Não foi possível salvar."), "erro");
    }
  });
  const alternaDia = (d: number) => setC({ ...c, dias_semana: c.dias_semana.includes(d) ? c.dias_semana.filter((x) => x !== d) : [...c.dias_semana, d].sort((a, b) => a - b) });

  return (
    <section className="cm-ia" data-testid="atendimento-ia">
      <label className="cm-ativo">
        <span>Responder automaticamente os clientes no WhatsApp</span>
        <Switch checked={c.ligado} onChange={(v) => setC({ ...c, ligado: v })} label="Respostas automáticas ativadas" />
      </label>
      {!dados.canal_pronto && <p className="cm-nota">Ative e conecte o canal de WhatsApp acima antes de ativar as respostas automáticas.</p>}
      {!dados.ia_disponivel && <p className="cm-nota">A IA ainda não está configurada no servidor: nada será respondido até lá.</p>}
      {!dados.ia_empresa_ligada && <p className="cm-nota">A IA da empresa está desativada em Configurações › IA: as respostas automáticas ficam suspensas.</p>}
      <div className="cm-ia-grade">
        <Field label="Responder a partir de" hint="Vazio nos dois = o dia todo. Horário de Brasília.">
          <Input type="time" value={c.horario_inicio} onChange={(e) => setC({ ...c, horario_inicio: e.target.value })} aria-label="Início do horário das respostas automáticas" />
        </Field>
        <Field label="até" error={horarioIncompleto ? "Preencha os dois horários." : undefined}>
          <Input type="time" value={c.horario_fim} onChange={(e) => setC({ ...c, horario_fim: e.target.value })} aria-label="Fim do horário das respostas automáticas" />
        </Field>
        <Field label="Tom das respostas">
          <Select value={c.tom} onChange={(e) => setC({ ...c, tom: e.target.value as ConfigIA["tom"] })} options={TONS} aria-label="Tom das respostas" />
        </Field>
        <Field label="Máximo por conversa, por dia" hint="Acima desse número, a conversa é encaminhada a uma pessoa.">
          <InputInteiro min={1} max={50} value={c.max_respostas_dia} onChange={(n) => setC({ ...c, max_respostas_dia: n ?? 1 })} aria-label="Máximo de respostas automáticas por conversa e por dia" />
        </Field>
        <Field label="Gasto máximo por dia (US$)" hint="Apenas destas respostas, dentro do teto de IA da empresa. 0 desativa.">
          <InputDecimal value={c.teto_diario_usd} onChange={(n) => setC({ ...c, teto_diario_usd: Math.min(100, Math.max(0, n ?? 0)) })} aria-label="Gasto máximo por dia com respostas automáticas, em dólares" />
        </Field>
        <Field label="Loja que a IA informa" hint="Preço, estoque e endereço desta loja.">
          <Select value={c.loja_id ?? ""} onChange={(e) => setC({ ...c, loja_id: e.target.value || null })} placeholder="A primeira loja ativa" options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} aria-label="Loja que a IA informa" />
        </Field>
        <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
      </div>
      <div className="cm-dias" role="group" aria-label="Dias da semana das respostas automáticas">
        {DIAS.map(({ n, nome }) => (
          <button key={n} type="button" className={`cm-chip cm-dia ${c.dias_semana.includes(n) ? "on" : ""}`} aria-pressed={c.dias_semana.includes(n)} onClick={() => alternaDia(n)}>
            {nome}
          </button>
        ))}
      </div>
      <Field label="Horário de funcionamento da loja" hint="A IA repete este texto ao cliente. Sem ele, a pergunta é encaminhada a uma pessoa.">
        <textarea rows={2} maxLength={300} value={c.horario_loja} onChange={(e) => setC({ ...c, horario_loja: e.target.value })} aria-label="Horário de funcionamento da loja" placeholder="Seg a sáb, das 8h às 18h" />
      </Field>
      <ul className="cm-ia-regras muted">
        <li>A IA apenas consulta: preço e estoque dos produtos à venda, endereço e horário, e a situação dos pedidos do próprio cliente. Não cria pedido, não concede desconto e não envia link de pagamento.</li>
        <li>Reclamação, negociação, pagamento, pedido de atendente e qualquer dúvida são encaminhados a uma pessoa: a conversa fica «Precisa de atendente» e o sino avisa.</li>
        <li>Toda resposta termina com «Resposta automática». Quem respondeu SAIR não recebe nada.</li>
      </ul>
      <div className="cm-ia-rodape">
        <span className="muted" data-testid="ia-resumo-dia">
          Hoje: {dados.respostas_hoje} respostas, {dados.encaminhadas_hoje} encaminhadas, US$ {numeroCasas(dados.gasto_hoje_usd, 2)} gastos.
        </span>
        <button className="btn" onClick={() => void salvar()} disabled={!mudou || salvando || horarioIncompleto || c.dias_semana.length === 0} data-testid="ia-salvar">
          Salvar
        </button>
      </div>
    </section>
  );
}

const pick = (d: Resposta): ConfigIA => ({
  ligado: d.ligado,
  horario_inicio: d.horario_inicio,
  horario_fim: d.horario_fim,
  dias_semana: d.dias_semana,
  tom: d.tom,
  max_respostas_dia: d.max_respostas_dia,
  teto_diario_usd: d.teto_diario_usd,
  loja_id: d.loja_id,
  horario_loja: d.horario_loja,
});

/** Respostas automáticas de IA no WhatsApp (Configurações › Canais de mensagem). */
export function AtendimentoIA() {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["atendimento-ia"], queryFn: () => api.call(api.client.GET("/atendimento-ia/config")) as Promise<Resposta> });
  return (
    <>
      <h2 className="cm-titulo">Respostas automáticas com IA</h2>
      <p className="muted cm-intro">A IA responde às perguntas simples dos clientes no WhatsApp e encaminha as demais à equipe. Vem desativada.</p>
      {q.isPending && <Spinner />}
      {!q.isPending && !q.data && <ErroCarregar q={q} oque="as respostas automáticas" />}
      {q.data && <Formulario key={JSON.stringify(pick(q.data))} dados={q.data} onSalvo={() => qc.invalidateQueries({ queryKey: ["atendimento-ia"] })} />}
    </>
  );
}
