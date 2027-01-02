import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { hojeISO, intervaloDoMes, mesAno } from "../lib/datas";
import { dataBR } from "../lib/format";
import { msgErro } from "../lib/erro";
import { inteiro, numeroEntre } from "../lib/numeros";
import { api } from "../lib/session";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../ui/ErroCarregar";
import { TabelaResponsiva } from "../ui/ListaCartoes";
import { CATEGORIA_META_DESC } from "../ui/ModeloOficialCampos";
import { Field, Input, InputInteiro, Spinner, Switch, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { useMarcarSujo } from "./secoesNoCelular";

// CH: o que a empresa ajusta no canal de WhatsApp (conectar o número, regras de envio) e os modelos de texto.
// Nada daqui envia mensagem: o envio real só existe quando a plataforma o liga (NITROUS_MENSAGERIA_ENVIO_REAL).

export type RegrasCanal = {
  silencio_inicio: string;
  silencio_fim: string;
  limite_por_dia: number;
  limite_por_contato_dia: number;
  cobranca_ativa: boolean;
  tem_instancia: boolean;
};

type Conexao = { provedor: string; situacao: "conectado" | "conectando" | "desconectado" | "ausente" | "indisponivel"; conectado: boolean; qr_imagem?: string; qr_codigo?: string };
const SITUACAO: Record<Conexao["situacao"], { texto: string; classe: string }> = {
  conectado: { texto: "Número conectado", classe: "s-ok" },
  conectando: { texto: "Aguardando a leitura do QR code", classe: "s-wait" },
  desconectado: { texto: "Número desconectado", classe: "s-draft" },
  ausente: { texto: "Número ainda não conectado", classe: "s-draft" },
  indisponivel: { texto: "Sem conexão neste provedor", classe: "s-draft" },
};

/** Conexão do número da empresa (QR code). Só aparece com o canal configurado e um provedor que conecta número. */
export function ConexaoWhatsApp({ podeEditar }: { podeEditar: boolean }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [qr, setQr] = useState<Conexao | null>(null);
  const estado = useQuery({
    queryKey: ["whatsapp-conexao"],
    queryFn: () => api.call(api.client.GET("/canais-mensagem/whatsapp/conexao")) as Promise<Conexao>,
    refetchInterval: (q) => (q.state.data?.situacao === "conectando" ? 3_000 : 20_000),
  });
  const atual = estado.data;
  useEffect(() => {
    if (atual?.conectado) setQr(null);
  }, [atual?.conectado]);
  // uma trava só para os dois botões: conectar e desconectar nunca correm juntos
  const { executar, ocupado } = useAcaoUnica(async (acao: "conectar" | "desconectar") => {
    try {
      if (acao === "conectar") {
        const r = (await api.call(api.client.POST("/canais-mensagem/whatsapp/conectar"))) as Conexao;
        setQr(r.conectado ? null : r);
        await qc.invalidateQueries({ queryKey: ["whatsapp-conexao"] });
        toast(r.conectado ? "Número conectado." : "Leia o QR code com o WhatsApp do celular.");
      } else {
        await api.call(api.client.POST("/canais-mensagem/whatsapp/desconectar"));
        setQr(null);
        await qc.invalidateQueries({ queryKey: ["whatsapp-conexao"] });
        toast("Número desconectado.");
      }
    } catch (e) {
      toast(msgErro(e, `Não foi possível ${acao} agora.`), "erro");
    }
  });
  if (estado.isPending) return <Spinner />;
  if (estadoDaLista(estado, false) === "erro") return <ErroCarregar q={estado} oque="a conexão do WhatsApp" />;
  if (!atual || atual.situacao === "indisponivel") return null;

  const s = SITUACAO[atual.situacao];
  return (
    <div className="cm-conexao" data-testid="whatsapp-conexao" data-situacao={atual.situacao}>
      <div className="cm-conexao-linha">
        <span className={`status ${s.classe}`}>{s.texto}</span>
        {podeEditar && !atual.conectado && (
          <button className="btn sm" onClick={() => void executar("conectar")} disabled={ocupado} aria-busy={ocupado} data-testid="whatsapp-conectar">
            Conectar o número
          </button>
        )}
        {podeEditar && atual.conectado && (
          <button className="btn sm ghost" onClick={() => void executar("desconectar")} disabled={ocupado} aria-busy={ocupado} data-testid="whatsapp-desconectar">
            Desconectar
          </button>
        )}
      </div>
      {qr?.qr_imagem && (
        <div className="cm-qr">
          <img src={qr.qr_imagem} alt="QR code para conectar o WhatsApp" width={200} height={200} data-testid="whatsapp-qr" />
          <p className="muted">No celular: WhatsApp › Aparelhos conectados › Conectar um aparelho, e aponte a câmera para este código.</p>
        </div>
      )}
    </div>
  );
}

/** Horário de silêncio, tetos e lembretes de cobrança do canal de WhatsApp. */
export function RegrasEnvio({ regras, podeEditar, salvar, salvando }: { regras: RegrasCanal; podeEditar: boolean; salvar: (r: Partial<RegrasCanal>) => Promise<void>; salvando: boolean }) {
  const [r, setR] = useState(regras);
  const mudou = JSON.stringify(r) !== JSON.stringify(regras);
  useMarcarSujo(mudou);
  // um horário só (ou os dois iguais) o servidor entende como «sem silêncio»: avisa em vez de apagar o que foi digitado
  const silencioIncompleto = !r.silencio_inicio !== !r.silencio_fim || (!!r.silencio_inicio && r.silencio_inicio === r.silencio_fim);
  return (
    <fieldset className="cm-regras" data-testid="regras-envio" disabled={!podeEditar}>
      <legend>Regras de envio aos clientes</legend>
      <div className="cm-regras-grade">
        <Field label="Silêncio a partir de" hint="Sem mensagens a clientes neste intervalo; elas aguardam o fim do intervalo.">
          <Input type="time" value={r.silencio_inicio} onChange={(e) => setR({ ...r, silencio_inicio: e.target.value })} aria-label="Início do horário de silêncio" />
        </Field>
        <Field label="até">
          <Input type="time" value={r.silencio_fim} onChange={(e) => setR({ ...r, silencio_fim: e.target.value })} aria-label="Fim do horário de silêncio" />
        </Field>
        <Field label="Limite por dia" hint="Mensagens por 24 h no canal.">
          <InputInteiro min={1} max={5000} vazio={1} value={r.limite_por_dia} onChange={(n) => setR({ ...r, limite_por_dia: n ?? 1 })} aria-label="Limite de mensagens por dia" />
        </Field>
        <Field label="Limite por cliente" hint="Mensagens ativas por cliente em 24 h.">
          <InputInteiro min={1} max={50} vazio={1} value={r.limite_por_contato_dia} onChange={(n) => setR({ ...r, limite_por_contato_dia: n ?? 1 })} aria-label="Limite de mensagens por cliente" />
        </Field>
      </div>
      {silencioIncompleto && <p className="cm-nota" role="status">Para o silêncio, informe o início e o fim, com horários diferentes (ou deixe os dois vazios).</p>}
      <label className="cm-ativo">
        <span>Lembretes de cobrança por WhatsApp (a mesma régua do e-mail)</span>
        <Switch checked={r.cobranca_ativa} onChange={(v) => setR({ ...r, cobranca_ativa: v })} label="Lembretes de cobrança por WhatsApp" />
      </label>
      {podeEditar && (
        <button className="btn sm" onClick={() => salvar(r)} disabled={!mudou || silencioIncompleto || salvando} data-testid="regras-salvar">
          Salvar regras
        </button>
      )}
    </fieldset>
  );
}

type Modelo = { tipo: "pedido" | "orcamento" | "cobranca" | "situacao"; nome: string; texto: string; padrao: string; editado: boolean; variaveis: string[]; previa: string };

function CartaoModelo({ modelo, podeEditar }: { modelo: Modelo; podeEditar: boolean }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [texto, setTexto] = useState(modelo.texto);
  useMarcarSujo(texto.trim() !== modelo.texto.trim());
  const area = useRef<HTMLTextAreaElement>(null);
  const { executar: salvar, ocupado: salvando } = useAcaoUnica(async (novo: string) => {
    try {
      await api.call(api.client.PUT("/canais-mensagem/modelos/{tipo}", { params: { path: { tipo: modelo.tipo } }, body: { texto: novo } }));
      await qc.invalidateQueries({ queryKey: ["modelos-mensagem"] });
      toast(novo ? "Modelo salvo." : "Texto padrão restaurado.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível salvar o modelo."), "erro");
    }
  });
  function inserir(v: string) {
    const a = area.current;
    const ini = a?.selectionStart ?? texto.length;
    const fim = a?.selectionEnd ?? texto.length;
    setTexto(texto.slice(0, ini) + `{${v}}` + texto.slice(fim));
    setTimeout(() => a?.focus(), 0);
  }
  return (
    <section className="cm-modelo" data-testid={`modelo-${modelo.tipo}`} data-editado={modelo.editado ? "1" : "0"}>
      <h3>{modelo.nome}</h3>
      <textarea ref={area} rows={4} maxLength={1500} value={texto} onChange={(e) => setTexto(e.target.value)} disabled={!podeEditar} aria-label={`Texto do modelo: ${modelo.nome}`} />
      {podeEditar && (
        <div className="cm-vars" aria-label="Variáveis">
          {modelo.variaveis.map((v) => (
            <button key={v} type="button" className="cm-chip cm-var" onClick={() => inserir(v)}>{`{${v}}`}</button>
          ))}
        </div>
      )}
      <p className="muted cm-previa-rotulo">Visualização do cliente (com dados de exemplo):</p>
      <pre className="cm-previa" data-testid="modelo-previa">{modelo.previa}</pre>
      {podeEditar && (
        <div className="cm-acoes">
          <button className="btn sm" onClick={() => void salvar(texto)} disabled={salvando || texto.trim() === modelo.texto.trim() || !texto.trim()} aria-busy={salvando}>Salvar modelo</button>
          {modelo.editado && <button className="btn sm ghost" onClick={() => void salvar("")} disabled={salvando}>Restaurar padrão</button>}
        </div>
      )}
    </section>
  );
}

/** Modelos de texto dos pedidos, orçamentos, lembretes de cobrança e avisos de situação. */
export function ModelosMensagem({ podeEditar }: { podeEditar: boolean }) {
  const modelos = useQuery({ queryKey: ["modelos-mensagem"], queryFn: () => api.call(api.client.GET("/canais-mensagem/modelos")) as Promise<Modelo[]>, enabled: podeEditar });
  if (!podeEditar) return null;
  return (
    <>
      <h2 className="cm-titulo">Modelos de mensagem</h2>
      <p className="muted cm-intro">Textos enviados aos clientes. Toda mensagem termina com o aviso «responda SAIR»: quem responde assim deixa de receber.</p>
      {modelos.isPending && <Spinner />}
      {estadoDaLista(modelos, false) === "erro" && <ErroCarregar q={modelos} oque="os modelos de mensagem" />}
      <div className="cm-modelos">
        {(modelos.data ?? []).map((m) => (
          <CartaoModelo key={`${m.tipo}-${m.texto}`} modelo={m} podeEditar={podeEditar} />
        ))}
      </div>
    </>
  );
}

const usdMeta = (micro: number) => `US$ ${numeroEntre(micro / 1_000_000, 2, 4)}`;

/** WA-T3: visão de uso e gasto estimado do WhatsApp oficial por categoria da Meta no período. Só aparece quando o transporte oficial está conectado ou em uso. */
export function UsoWhatsAppOficial({ podeVer }: { podeVer: boolean }) {
  const mes = intervaloDoMes(0);
  const [de, setDe] = useState(mes.de);
  const [ate, setAte] = useState(hojeISO());
  const intervaloInvalido = !!de && !!ate && de > ate;

  const estado = useQuery({
    queryKey: ["wa-oficial-estado"],
    queryFn: () => api.call(api.client.GET("/canais-mensagem/whatsapp/oficial")),
    enabled: podeVer,
  });
  const mostrar = !!estado.data?.disponivel && (!!estado.data.conectada || !!estado.data.em_uso);

  const uso = useQuery({
    queryKey: ["wa-oficial-uso", de, ate],
    queryFn: () =>
      api.call(
        api.client.GET("/canais-mensagem/whatsapp/oficial/uso", {
          params: { query: { de: de || undefined, ate: ate || undefined } },
        }),
      ),
    enabled: podeVer && mostrar && !intervaloInvalido,
  });

  if (!podeVer) return null;
  if (estado.isError) return <ErroOpcoes q={estado} oque="o estado do WhatsApp oficial" />;
  if (!mostrar) return null;

  const u = uso.data;
  return (
    <section className="cm-uso" data-testid="wa-oficial-uso-secao">
      <h2 className="cm-titulo">Uso do WhatsApp oficial</h2>
      <p className="muted cm-intro">
        Mensagens enviadas pela API oficial da Meta e gasto estimado por categoria de cobrança no período.
      </p>
      <div className="cm-uso-filtros">
        <Field label="De">
          <Input type="date" value={de} onChange={(e) => setDe(e.target.value)} aria-label="Início do período de uso do WhatsApp oficial" data-testid="wa-uso-de" />
        </Field>
        <Field label="Até">
          <Input type="date" value={ate} onChange={(e) => setAte(e.target.value)} aria-label="Fim do período de uso do WhatsApp oficial" data-testid="wa-uso-ate" />
        </Field>
      </div>
      {intervaloInvalido && (
        <p className="cm-nota" role="status" data-testid="wa-uso-intervalo-erro">
          A data inicial não pode ser posterior à data final.
        </p>
      )}
      {!intervaloInvalido && uso.isPending && <Spinner />}
      {!intervaloInvalido && estadoDaLista(uso, false) === "erro" && <ErroCarregar q={uso} oque="o uso do WhatsApp oficial" />}
      {!intervaloInvalido && u && (
        <>
          <div className="cm-resumo" data-testid="wa-uso-resumo">
            <span className="cm-chip">
              Enviadas: <b className="num">{inteiro(u.total_mensagens)}</b>
            </span>
            <span className="cm-chip">
              Estimado: <b className="num">{usdMeta(u.estimado_microusd)}</b>
            </span>
            {u.bloqueadas > 0 && (
              <span className="cm-chip">
                Retidas: <b className="num">{inteiro(u.bloqueadas)}</b>
              </span>
            )}
            {u.falhas > 0 && (
              <span className="cm-chip">
                Falhas: <b className="num">{inteiro(u.falhas)}</b>
              </span>
            )}
          </div>
          <TabelaResponsiva
            rotulo="Uso do WhatsApp oficial por categoria"
            className="table-wrap reveal"
            colunas={[
              { id: "0", label: "Categoria", prioridade: 1, principal: true },
              { id: "1", label: "Enviadas", prioridade: 1 },
              { id: "2", label: "Entregues", prioridade: 2 },
              { id: "3", label: "Lidas", prioridade: 3 },
              { id: "4", label: "Tarifa de ref.", prioridade: 3 },
              { id: "5", label: "Estimado", prioridade: 1 },
            ]}
          >
            <table>
              <thead>
                <tr>
                  <th>Categoria</th>
                  <th className="r">Enviadas</th>
                  <th className="r">Entregues</th>
                  <th className="r">Lidas</th>
                  <th className="r">Tarifa de ref.</th>
                  <th className="r">Estimado</th>
                </tr>
              </thead>
              <tbody>
                {u.categorias.map((c) => (
                  <tr key={c.categoria} data-testid={`wa-uso-cat-${c.categoria}`}>
                    <td>{CATEGORIA_META_DESC[c.categoria] ?? c.categoria}</td>
                    <td className="r num">{inteiro(c.mensagens)}</td>
                    <td className="r num">{inteiro(c.entregues)}</td>
                    <td className="r num">{inteiro(c.lidas)}</td>
                    <td className="r num">{c.categoria === "service" ? "Ver franquia" : usdMeta(c.tarifa_microusd)}</td>
                    <td className="r num">{c.categoria === "service" ? "Não estimado" : usdMeta(c.estimado_microusd)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
          <ul className="cm-uso-franquia" data-testid="wa-uso-franquia">
            {u.servico_por_mes.map((m) => (
              <li key={m.mes}>
                {mesAno(Number(m.mes.slice(0, 4)), Number(m.mes.slice(5)) - 1)}: <b className="num">{inteiro(m.mensagens)}</b>{" "}
                {m.franquia > 0 ? `de ${inteiro(m.franquia)} mensagens de serviço gratuitas do número` : "mensagens de serviço (antes da franquia)"}
                {m.excedente > 0 && <span className="status s-wait">{inteiro(m.excedente)} acima da franquia</span>}
              </li>
            ))}
          </ul>
          <p className="muted cm-uso-nota">
            Desde 01/10/2026 a Meta concede 1.000 mensagens de serviço gratuitas por número a cada mês; o excedente é cobrado por ela e <b>não está na estimativa</b>. As demais categorias são estimadas em dólar, sobre as mensagens <b>entregues</b> (a Meta cobra na entrega), por tarifas de referência do Brasil (conferidas em {dataBR(u.tarifas_conferidas_em)}), que a Meta pode alterar. A cobrança real vem na fatura da Meta; mensagens retidas ou com falha não entram.
          </p>
        </>
      )}
    </section>
  );
}
