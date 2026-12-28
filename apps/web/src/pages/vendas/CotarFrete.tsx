import { msgFixa, msgErro } from "../../lib/erro";
import { ehProblema, type Schemas } from "@nitrous/api-client";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { brl, digits, maskCEP } from "../../lib/format";
import { api } from "../../lib/session";
import { Button, Field, Input, Modal, useToast } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { n2, parseNum } from "../../lib/numeros";
import { consultarCEP } from "../../lib/consulta-cep";

// ME-01: «Cotar frete» no formulário de venda e orçamento. O CEP de origem é o da loja (cadastro da empresa); o destino vem do
// endereço de entrega ou do cliente; peso e medidas vêm do cadastro dos produtos (ou de uma caixa informada à mão). Escolher um
// serviço só preenche o valor do frete: nada é comprado nem gravado aqui.

type Cotacao = Schemas["FreteCotacao"];

export function CotarFrete({ aberto, aoFechar, loja, itens, valorPedido, cepInicial, aoEscolher }: {
  aberto: boolean;
  aoFechar: () => void;
  loja?: string; // loja do documento: o CEP de origem e as regras de frete próprio são dela
  itens: { item_id: string; quantidade: string }[];
  valorPedido?: number; // mercadoria sem o frete: a regra «frete grátis acima de X» do frete próprio
  cepInicial: () => Promise<string>;
  aoEscolher: (valor: string, rotulo: string) => void;
}) {
  const [cep, setCep] = useState("");
  const [caixa, setCaixa] = useState(false);
  const [pacote, setPacote] = useState({ peso_kg: "", largura_cm: "", altura_cm: "", comprimento_cm: "" });
  const toast = useToast();
  const [carregando, setCarregando] = useState(false);
  const [erro, setErro] = useState("");
  const [semConexao, setSemConexao] = useState(false); // o conflito frete-conexao: falta conectar ou reconectar o Melhor Envio
  const [cotacao, setCotacao] = useState<Cotacao | null>(null);

  useEffect(() => {
    if (!aberto) return;
    setCotacao(null);
    setErro("");
    let vivo = true;
    void cepInicial().then((c) => vivo && c && setCep((atual) => atual || digits(c))).catch(() => undefined); // melhor-esforço: só sugere o CEP da loja; sem ele a pessoa digita o de entrega do mesmo jeito
    return () => { vivo = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reinicia só ao abrir; cepInicial muda a cada render
  }, [aberto]);

  // Os outros provedores só entram no texto quando estão conectados (quem usa só o Melhor Envio vê a tela de sempre). Sem a permissão de ver a
  // Central, o texto fica o do Melhor Envio.
  // erro-silencioso: só escolhe os nomes dos provedores no texto de ajuda; a cotação não depende dele
  const catalogo = useQuery({ queryKey: ["integracoes", "catalogo", "frete"], enabled: aberto, staleTime: 60_000, retry: false, queryFn: () => api.call(api.client.GET("/integracoes/catalogo")) });
  const ligado = (id: string) => !!catalogo.data?.items.some((i) => i.id === id && (i.estado === "conectada" || i.estado === "erro"));
  const regras = useQuery({ queryKey: ["frete-regras"], enabled: aberto, staleTime: 60_000, retry: false, queryFn: () => api.call(api.client.GET("/frete-regras")) });
  const propria = !!regras.data?.some((r) => r.ativo);
  const nomes = [["me", "do Melhor Envio"], ["correios", "dos Correios"], ["jadlog", "da Jadlog"]].filter(([id]) => ligado(id)).map(([, n]) => n).concat(propria ? ["da entrega própria"] : []);
  const quem = nomes.length === 0 ? "do Melhor Envio" : nomes.length === 1 ? nomes[0] : `${nomes.slice(0, -1).join(", ")} e ${nomes[nomes.length - 1]}`;
  const semItens = itens.length === 0;
  async function cotar() {
    setCarregando(true);
    setErro("");
    setSemConexao(false);
    setCotacao(null);
    try {
      const usaCaixa = caixa || semItens;
      // a cidade e o bairro do CEP alimentam as regras de frete próprio por cidade e bairro; sem a consulta a cotação segue sem eles
      // (só com regra de frete próprio ativa, com prazo curto: se a consulta falhar ou demorar, cota sem cidade e bairro)
      // ROB-101: a cotação sai assim mesmo, mas a pessoa fica sabendo que as regras por cidade e bairro podem não ter valido
      let semLocal = false;
      let falhaCep: unknown;
      const local = propria
        ? await Promise.race([
            consultarCEP(cep).catch((e) => { semLocal = true; falhaCep = e; return null; }),
            new Promise<null>((ok) => setTimeout(() => { semLocal = true; ok(null); }, 3000)),
          ])
        : null;
      if (propria && !local && semLocal) toast(msgFixa(falhaCep, "Não foi possível consultar a cidade e o bairro do CEP. A cotação foi feita sem eles: o frete próprio por cidade e bairro pode não ter sido aplicado."), "erro");
      const entrega = { cidade_ibge: local?.codigo_ibge || undefined, bairro: local?.bairro || undefined, valor_pedido: propria && valorPedido && valorPedido > 0 ? valorPedido.toFixed(2) : undefined };
      const r = await api.call(api.client.POST("/vendas/frete/cotar", {
        body: usaCaixa
          ? { loja_id: loja, cep_destino: digits(cep), ...entrega, pacote: { peso_kg: String(parseNum(pacote.peso_kg)), largura_cm: String(parseNum(pacote.largura_cm)), altura_cm: String(parseNum(pacote.altura_cm)), comprimento_cm: String(parseNum(pacote.comprimento_cm)) } }
          : { loja_id: loja, cep_destino: digits(cep), ...entrega, itens },
      }));
      setCotacao(r);
    } catch (e) {
      setSemConexao(ehProblema(e, "frete-conexao"));
      setErro(msgErro(e, "Não foi possível cotar agora. Tente novamente em instantes."));
    } finally {
      setCarregando(false);
    }
  }
  const num = (k: keyof typeof pacote, rotulo: string) => (
    <Field label={rotulo}>
      <input className="num" inputMode="decimal" value={pacote[k]} onChange={(e) => setPacote({ ...pacote, [k]: e.target.value })} aria-label={rotulo} />
    </Field>
  );
  const cepOk = digits(cep).length === 8;
  const varios = new Set(cotacao?.opcoes.map((o) => o.provedor)).size > 1; // só rotula «via» quando mais de um provedor cotou

  return (
    <Modal open={aberto} onClose={aoFechar} title="Cotar frete" footer={<button type="button" className="btn" onClick={aoFechar}>Fechar</button>}>
      <div className="frete-cotar" data-testid="frete-cotar">
        <p className="muted">Cotação {quem} com o CEP da sua loja, o CEP do cliente e o peso e as medidas dos produtos. A seleção de um serviço preenche o valor do frete.</p>
        {/* sem as regras, a cotação sai sem a cidade e o bairro que a entrega própria usa (o catálogo só muda o texto acima) */}
        <ErroOpcoes q={regras} oque="as regras de frete próprio" />
        <Field label="CEP de entrega" req>
          <Input kind="cep" value={maskCEP(cep)} onChange={(e) => setCep(digits(e.target.value))} aria-label="CEP de entrega" data-testid="frete-cep" />
        </Field>
        {!semItens && (
          <label className="ck">
            <input type="checkbox" checked={caixa} onChange={(e) => setCaixa(e.target.checked)} /> Informar a caixa manualmente
            <small className="muted"> · no lugar do peso e das medidas dos produtos</small>
          </label>
        )}
        {semItens && <p className="muted">Sem produtos no pedido ainda: informe a caixa.</p>}
        {(caixa || semItens) && (
          <div className="fgrid g4" data-testid="frete-caixa">
            {num("peso_kg", "Peso (kg)")}
            {num("largura_cm", "Largura (cm)")}
            {num("altura_cm", "Altura (cm)")}
            {num("comprimento_cm", "Comprimento (cm)")}
          </div>
        )}
        <div className="frete-acoes">
          <Button className="primary" type="button" carregando={carregando} disabled={!cepOk} onClick={() => void cotar()} data-testid="frete-calcular">Cotar</Button>
        </div>
        {erro && (
          <div className="frete-erro" role="alert" data-testid="frete-erro">
            {erro}
            {semConexao && <> <Link to={"/configuracoes/integracoes" as never} search={{ app: "me" } as never}>Abrir a Central de integrações</Link></>}
          </div>
        )}
        {cotacao && (
          <>
            <p className="muted" data-testid="frete-rota">De {maskCEP(cotacao.cep_origem)} para {maskCEP(cotacao.cep_destino)}{cotacao.ambiente === "sandbox" ? " · teste (sandbox)" : ""}</p>
            {cotacao.avisos.length > 0 && (
              <ul className="frete-avisos muted" data-testid="frete-avisos" aria-label="Avisos da cotação">
                {cotacao.avisos.map((a) => <li key={a}>{a}</li>)}
              </ul>
            )}
            <ul className="frete-ops" aria-label="Serviços de frete">
              {cotacao.opcoes.map((o) => (
                <li key={`${o.provedor}:${o.servico_id}`} className={o.disponivel ? "" : "off"} data-testid="frete-opcao">
                  <div>
                    <b>{o.servico}</b> <span className="muted">· {o.transportadora}{varios && o.provedor_nome !== o.transportadora ? ` · via ${o.provedor_nome}` : ""}</span>
                    <small>{o.disponivel ? o.prazo : o.erro || "Indisponível para este trecho"}</small>
                  </div>
                  {o.disponivel && <span className="num frete-valor">{brl(o.valor)}</span>}
                  <button type="button" className="btn sm" disabled={!o.disponivel} onClick={() => { aoEscolher(n2(o.valor), `${o.transportadora} ${o.servico}`); aoFechar(); }} aria-label={`Usar ${o.servico} ${o.transportadora}`}>Usar</button>
                </li>
              ))}
            </ul>
            {cotacao.opcoes.length === 0 && <p className="muted" data-testid="frete-vazio">{cotacao.provedor === "me" ? "O Melhor Envio não retornou serviços para este trecho." : "Nenhuma opção de frete atende este destino e este peso."}</p>}
          </>
        )}
      </div>
    </Modal>
  );
}
