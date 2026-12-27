import type { Schemas } from "@nitrous/api-client";
import { Sparkle } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { apagar, gravarJson, lerJson } from "../../lib/armazenamento";
import { msgErroSimples } from "../../lib/erro";
import { api, useCan } from "../../lib/session";
import { Field, Modal, Spinner } from "../../ui/ui";
import { n2, parseNum } from "../../lib/numeros";
import { dataBRd } from "./comum";

/** FIN-02: «Adicionar com IA». A frase vira um rascunho; nada é gravado, quem confirma é o formulário de sempre. */
export type RascunhoIA = Schemas["RascunhoLancamento"];
type Ref = Schemas["RascunhoRef"];
export type TipoRascunho = "pagar" | "receber" | "fixa";

const CHAVE = "fin-rascunho-ia";

export function guardarRascunho(tipo: TipoRascunho, r: RascunhoIA) {
  gravarJson("sessao", CHAVE, { tipo, r, em: Date.now() }); // sem armazenamento: o formulário abre vazio
}

type Guardado = { tipo: TipoRascunho; r: RascunhoIA; em: number };
const ehGuardado = (v: unknown): v is Guardado => typeof v === "object" && v !== null && "tipo" in v && "r" in v && "em" in v;

/** Lê o rascunho guardado (só do mesmo tipo e de poucos minutos atrás). Quem o usa chama `limparRascunho`. */
export function lerRascunho(tipo: TipoRascunho): RascunhoIA | null {
  const x = lerJson<Guardado | null>("sessao", CHAVE, null, (v): v is Guardado | null => ehGuardado(v));
  return x && x.tipo === tipo && Date.now() - x.em < 10 * 60_000 ? x.r : null;
}

export function limparRascunho() {
  apagar("sessao", CHAVE);
}

/** O valor do rascunho vem como «350.00»; o formulário usa o formato da tela («350,00»). */
export const valorDoRascunho = (r: RascunhoIA) => (r.valor ? n2(parseNum(r.valor)) : "");

export function useRascunhoIA() {
  const can = useCan();
  return useQuery({
    queryKey: ["fin", "rascunho-ia-status"],
    enabled: can("ia.usar"),
    staleTime: 60_000,
    queryFn: () => api.call(api.client.GET("/financeiro/rascunho-ia/status")),
  });
}

/** Botão «Adicionar com IA»: some sem chave de IA (com a dica no lugar) e sem permissão. */
export function BotaoAdicionarIA({ tipo, onPronto }: { tipo: TipoRascunho; onPronto: (r: RascunhoIA) => void }) {
  const can = useCan();
  // erro-silencioso: sem o status o botão some e o formulário segue como sempre (a IA é só um atalho)
  const st = useRascunhoIA();
  const [aberto, setAberto] = useState(false);
  if (!can("ia.usar") || !st.data) return null;
  if (!st.data.disponivel)
    return (
      <span className="fin-ia-dica" data-testid="adicionar-ia-dica" title={st.data.dica}>
        <Sparkle className="ic" aria-hidden="true" /> IA desativada
      </span>
    );
  return (
    <>
      <button className="btn" onClick={() => setAberto(true)} data-testid="adicionar-ia">
        <Sparkle className="ic" aria-hidden="true" />
        Adicionar com IA
      </button>
      {aberto && <AdicionarIAModal tipo={tipo} onClose={() => setAberto(false)} onPronto={(r) => (setAberto(false), onPronto(r))} />}
    </>
  );
}

const EXEMPLOS: Record<TipoRascunho, string> = {
  pagar: "paguei 350 de luz da loja 2 ontem",
  receber: "recebi 1.500 do cliente Mercado Serra hoje",
  fixa: "aluguel de 2.800 todo dia 10, conta Itaú",
};

const ROTULO_PESSOA: Record<TipoRascunho, string> = { pagar: "Fornecedor", receber: "Cliente", fixa: "Fornecedor" };

export function AdicionarIAModal({ tipo, onClose, onPronto }: { tipo: TipoRascunho; onClose: () => void; onPronto: (r: RascunhoIA) => void }) {
  const [texto, setTexto] = useState("");
  const [erro, setErro] = useState("");
  const [carregando, setCarregando] = useState(false);
  const [r, setR] = useState<RascunhoIA | null>(null);
  const [escolhas, setEscolhas] = useState<Record<string, Ref>>({});

  const entender = async () => {
    if (!texto.trim() || carregando) return;
    setErro("");
    setCarregando(true);
    try {
      setR(await api.call(api.client.POST("/financeiro/rascunho-ia", { body: { tipo, texto: texto.trim() } })));
      setEscolhas({});
    } catch (e) {
      setErro(msgErroSimples(e, "Não foi possível interpretar agora. Preencha o formulário diretamente."));
    } finally {
      setCarregando(false);
    }
  };

  const abrir = () => {
    if (!r) return;
    const campos: Record<string, Ref> = escolhas;
    onPronto({
      ...r,
      pessoa: campos.pessoa ?? r.pessoa,
      plano: campos.plano ?? r.plano,
      centro: campos.centro ?? r.centro,
      conta: campos.conta ?? r.conta,
      forma: campos.forma ?? r.forma,
      loja: campos.loja ?? r.loja,
    });
  };

  const linhas: [string, string | null | undefined][] = r
    ? [
        ["Descrição", r.descricao],
        ["Valor", r.valor ? `R$ ${n2(parseNum(r.valor))}` : ""],
        [tipo === "fixa" ? "Próximo vencimento" : r.pago ? "Data do pagamento" : "Vencimento", r.vencimento ? dataBRd(r.vencimento) : ""],
        [ROTULO_PESSOA[tipo], (escolhas.pessoa ?? r.pessoa)?.nome],
        ["Plano de contas", (escolhas.plano ?? r.plano)?.nome],
        ["Centro de custo", (escolhas.centro ?? r.centro)?.nome],
        ["Forma de pagamento", (escolhas.forma ?? r.forma)?.nome],
        ["Conta bancária", (escolhas.conta ?? r.conta)?.nome],
        ["Loja", (escolhas.loja ?? r.loja)?.nome],
      ]
    : [];

  return (
    <Modal
      open
      onClose={onClose}
      title="Adicionar com IA"
      footer={
        <>
          <button className="btn" onClick={onClose}>
            Cancelar
          </button>
          {r ? (
            <button className="btn primary" onClick={abrir} data-testid="ia-abrir-formulario">
              Abrir o formulário
            </button>
          ) : (
            <button className="btn primary" onClick={entender} disabled={carregando || !texto.trim()} data-testid="ia-entender">
              {carregando ? "Interpretando…" : "Interpretar"}
            </button>
          )}
        </>
      }
    >
      <div className="fin-ia">
        <Field label="Descreva em uma frase" hint={`Por exemplo: «${EXEMPLOS[tipo]}». Nada é salvo agora: a conferência é feita no formulário. A frase é enviada à IA com os nomes informados (fornecedor, cliente, loja); CPF, CNPJ, telefone, e-mail e conta bancária são substituídos por marcadores antes do envio.`}>
          <textarea
            rows={3}
            value={texto}
            maxLength={400}
            onChange={(e) => (setTexto(e.target.value), r && setR(null))}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) entender();
            }}
            placeholder={EXEMPLOS[tipo]}
            data-testid="ia-texto"
            aria-label="Frase do lançamento"
          />
        </Field>
        {carregando && <Spinner label="Lendo a frase" />}
        {erro && (
          <div className="fin-ia-erro" role="alert" data-testid="ia-erro">
            {erro}
          </div>
        )}
        {r && (
          <div className="fin-ia-rascunho" data-testid="ia-rascunho">
            <dl>
              {linhas
                .filter(([, v]) => v)
                .map(([k, v]) => (
                  <div key={k}>
                    <dt>{k}</dt>
                    <dd>{v}</dd>
                  </div>
                ))}
            </dl>
            {r.pago && tipo !== "fixa" && <p className="fin-ia-nota">A frase indica pagamento ou recebimento já realizado {tipo === "pagar" ? "pago" : "recebido"}: o formulário abre com a baixa marcada, para sua confirmação.</p>}
            {r.pendencias.map((p) => (
              <div key={p.campo} className="fin-ia-pend" role="group" aria-label={p.mensagem} data-testid={`ia-pendencia-${p.campo}`}>
                <p>{p.mensagem}</p>
                {p.opcoes.length > 0 && (
                  <div className="fin-ia-opcoes">
                    {p.opcoes.map((o) => (
                      <button key={o.id} className={`chip ${escolhas[p.campo]?.id === o.id ? "on" : ""}`} aria-pressed={escolhas[p.campo]?.id === o.id} onClick={() => setEscolhas((x) => ({ ...x, [p.campo]: o }))} data-testid="ia-opcao">
                        {o.nome}
                      </button>
                    ))}
                  </div>
                )}
              </div>
            ))}
            {r.avisos.map((a) => (
              <p key={a} className="fin-ia-nota" data-testid="ia-aviso">
                {a}
              </p>
            ))}
          </div>
        )}
      </div>
    </Modal>
  );
}
