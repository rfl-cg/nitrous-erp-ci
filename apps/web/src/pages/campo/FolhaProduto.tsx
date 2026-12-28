import type { Schemas } from "@nitrous/api-client";
import { Info, Warning } from "@phosphor-icons/react";
import { lazy, Suspense, useState } from "react";
import { hojeISO } from "../../lib/datas";
import { brl } from "../../lib/format";
import { useCan, useMe } from "../../lib/session";
import { Sheet, useToast } from "../../ui/ui";
import { comPromocoes, linhaDoItem, subCampo, useCarrinho, type OpcoesAdicionar } from "./carrinho";
import { Cheio, PrecoCondicional, SeloPromo } from "./Promo";
import { useRegrasCampo } from "./regras";
import { ChipAlternativas } from "./ChipAlternativas";
import { saldoVendavel } from "./alternativas-regras";
import { ContaResumo, ContaSheet, type PerfilConta } from "./Conta";
import { FotoProduto } from "../../ui/FotoProduto";
import { Stepper } from "./Stepper";
import { arred, n2, parseNum, virgula } from "../../lib/numeros";
import { useCasasQtd } from "./casas-qtd";
import { quantoDeixar } from "./quantidade-regras";
import { radiosTeclado } from "../../ui/useAbasTeclado";

type Item = Schemas["CampoItem"];

const ATALHOS = [5, 10, 20];
const LoteDoProduto = lazy(() => import("./celular/LoteDoProduto"));
const VisorFoto = lazy(() => import("../../ui/celular/VisorFoto").then((m) => ({ default: m.VisorFoto })));

/**
 * Folha do produto: variação (obrigatória quando existe), tabela de preço, quantidade e «Somar ao pedido». Quem tem
 * `relatorios.custos.ver` também vê a Conta da venda; os demais nem recebem o custo do servidor.
 */
export function FolhaProduto({ item, onClose, variacaoInicial = "", onAlternativa, noCelular }: { item: Item; onClose: () => void; variacaoInicial?: string; onAlternativa?: (alternativoId: string, codigo: string) => void; /** Pedido novo do celular (CEL-05): sem quantidade pronta e com a escolha do lote. */ noCelular?: boolean }) {
  const toast = useToast();
  const can = useCan();
  const { data: me } = useMe();
  const carrinho = useCarrinho();
  const [varId, setVarId] = useState(variacaoInicial);
  const [ampliada, setAmpliada] = useState(false);
  const [tabelaId, setTabelaId] = useState("");
  const [qtd, setQtd] = useState(1);
  const [preco, setPreco] = useState<string | null>(null); // preço negociado na Conta da venda (pt-BR)
  const [conta, setConta] = useState(false);
  const [perfil, setPerfil] = useState<PerfilConta>({});
  const [lotes, setLotes] = useState<OpcoesAdicionar["lotes"]>();

  const variacao = item.variacoes.find((v) => v.item_id === varId);
  const precos = variacao?.precos.length ? variacao.precos : item.precos;
  const tabela = precos.find((p) => p.tabela_id === tabelaId) ?? precos.find((p) => p.padrao) ?? precos[0];
  const precoTabela = tabela?.valor ?? "0";
  const exigeVariacao = item.possui_variacoes && !variacao;
  const controla = item.tipo !== "servico";
  const emLoja = Number(variacao ? variacao.estoque : item.estoque) || 0;
  const saldo = saldoVendavel(variacao ?? item, hojeISO()); // ALT-01b: lote vencido que o produto bloqueia não se vende
  const vencido = emLoja - saldo;
  const alternativas = (variacao ?? item).alternativas;
  const noPedido = carrinho.qtdDe(item.id);
  const rotulo = (n: number) => `${virgula(String(n))}${item.unidade ? ` ${item.unidade}` : ""}`;
  // o que este pedido já tem desta variação ocupa o saldo: somar à linha não pode passar dele
  const naLinha = carrinho.linhas.filter((l) => l.item_id === (variacao?.item_id ?? item.id) && l.variacao === (variacao?.variacao ?? "")).reduce((t, l) => t + (parseNum(l.quantidade) || 0), 0);
  const deixar = quantoDeixar(arred(saldo - naLinha, 3), useCasasQtd());
  const passa = arred(naLinha + qtd, 3) > saldo;
  const podeCusto = can("relatorios.custos.ver");
  // campo-54: a linha como entraria no pedido, para mostrar o «de/por» da quantidade escolhida (preço combinado não recebe promoção)
  const { promos } = useRegrasCampo();
  // o preço de uma unidade sem ajuste à mão (o da promoção, quando a quantidade a recebe): a Conta da venda abre com ele
  const semAjuste = comPromocoes([linhaDoItem(item, { variacao, tabela_id: tabela?.tabela_id, quantidade: qtd })], promos, hojeISO())[0];
  const promoConta = semAjuste.promo ? { de: parseNum(n2(precoTabela)), por: arred(subCampo(semAjuste) / qtd), origem: semAjuste.promo.origem } : undefined;
  const precoSemAjuste = n2(promoConta?.por ?? precoTabela);
  const precoUsado = preco ?? precoSemAjuste;
  // o lote (como no formulário completo, só produto sem variação): da linha que já está no pedido, ou da que vai entrar
  const comLote = !!noCelular && item.tipo === "produto" && !item.possui_variacoes;
  const linhaNoPedido = comLote ? carrinho.linhas.find((l) => l.item_id === item.id) : undefined;
  const opcoes = { variacao, tabela_id: tabela?.tabela_id, valor_unit: preco ? n2(preco) : undefined, quantidade: qtd, negociado: preco !== null, lotes: linhaNoPedido ? undefined : lotes };
  const linha = comPromocoes([linhaDoItem(item, opcoes)], promos, hojeISO())[0];
  // o «de» é sempre o preço sem promoção (o da tabela, ou o ajustado); o «por», o da linha com a promoção
  const cheio = (parseNum(preco ?? n2(precoTabela)) || 0) * qtd;
  const total = linha.promo ? subCampo(linha) : (parseNum(precoUsado) || 0) * qtd;

  const adicionar = () => {
    const { somou, desfazer } = carrinho.adicionar(item, opcoes);
    const semEstoque = controla && passa ? " · sem estoque suficiente na loja" : "";
    // somar à linha desfaz o lote escolhido (as quantidades por lote deixam de fechar)
    const aviso = somou && linhaNoPedido?.lotes?.length ? `${semEstoque} · o lote voltou à seleção do sistema` : semEstoque;
    toast(`${somou ? `Quantidade aumentada em ${virgula(String(qtd))}` : "Adicionado"}: ${item.nome}${variacao ? ` ${variacao.variacao}` : ""}${aviso}`, "ok", { rotulo: "Desfazer", aoTocar: desfazer });
    onClose();
  };

  return (
    <>
      <Sheet
        open
        onClose={onClose}
        title={item.nome}
        footer={
          <div className="cp-ft">
            <div className="cp-qk">
              {!noCelular && ATALHOS.map((n) => (
                <button key={n} type="button" className="cp-chip" onClick={() => setQtd((q) => arred(q + n, 3))} aria-label={`Mais ${n}`}>+{n}</button>
              ))}
              <span className="cp-qt">1 {item.unidade || "un"} = <b className="num">{brl(parseNum(precoUsado))}</b></span>
            </div>
            <div className="cp-qrow">
              <Stepper nome={item.nome} valor={qtd} onMenos={() => (setLotes(undefined), setQtd((q) => (q > 1 ? Math.max(1, arred(q - 1, 3)) : q)))} onMais={() => (setLotes(undefined), setQtd((q) => arred(q + 1, 3)))} onDigitar={(n) => (setLotes(undefined), setQtd(n))} />
              <button type="button" className="btn primary cp-cta" disabled={exigeVariacao || !tabela} onClick={adicionar} data-testid="campo-folha-adicionar">
                {exigeVariacao ? (
                  "Selecione a variação"
                ) : (
                  <>
                    <span>Adicionar ao pedido</span>
                    <small className="num">{linha.promo && <s>{brl(cheio)}</s>} {brl(total)} · {rotulo(qtd)}</small>
                  </>
                )}
              </button>
            </div>
          </div>
        }
      >
        <div className="cp-fh" data-testid="campo-folha">
          {item.foto_id ? (
            <button type="button" className="cp-ampliar" aria-label={`Ampliar a foto de ${item.nome}`} onClick={() => setAmpliada(true)} data-testid="campo-ampliar-foto">
              <FotoProduto id={item.foto_id} nome={item.nome} w={320} grande />
            </button>
          ) : (
            <FotoProduto nome={item.nome} grande />
          )}
          <div className="cp-fh-tx">
            <b>{item.nome}</b>
            <small><span className="mono">{variacao?.codigo ?? item.codigo}</span>{item.grupo_nome && <> · {item.grupo_nome}</>}</small>
            {controla && <small data-testid="campo-folha-estoque" className={saldo > 0 ? "" : "cp-semsaldo"}>{emLoja > 0 ? `${rotulo(emLoja)} em estoque${vencido > 0 ? ` · ${rotulo(vencido)} vencido` : ""}` : "Sem estoque"}</small>}
          </div>
        </div>

        {noPedido > 0 && (
          <div className="cp-alerta info" role="status" data-testid="campo-folha-nopedido">
            <Info className="ic" />
            <span>Já no pedido: <b>{rotulo(noPedido)}</b>. Ao adicionar, <b>a quantidade é somada na mesma linha</b>.</span>
          </div>
        )}
        {controla && (saldo <= 0 || passa) && !exigeVariacao && (
          <div className="cp-alerta wait" role="alert" data-testid="campo-folha-sem-estoque">
            <Warning className="ic" />
            <span className="cp-alerta-tx">{saldo <= 0 ? (vencido > 0 ? "O estoque desta loja está vencido." : "Sem estoque nesta loja.") : `Estoque de ${rotulo(saldo)}; quantidade solicitada: ${rotulo(qtd)}${naLinha > 0 ? `, com ${rotulo(arred(naLinha, 3))} já no pedido` : ""}.`} {vencido > 0 && passa ? "A regra do produto bloqueia a venda de lote vencido: a venda não é concluída sem um lote válido." : "É possível vender mesmo assim: trata-se de um aviso, sujeito à conferência do escritório."}
              {deixar > 0 && qtd > deixar && (
                <button type="button" className="btn cp-deixar" onClick={() => setQtd(deixar)} data-testid="campo-deixar">Manter {virgula(String(deixar))}</button>
              )}
            </span>
          </div>
        )}

        {controla && !exigeVariacao && passa && onAlternativa && !!alternativas?.length && (
          <ChipAlternativas itemId={variacao?.item_id ?? item.id} quantidade={qtd} nome={item.nome} onVer={onAlternativa} />
        )}

        {item.possui_variacoes && (
          <>
            <div className="cp-lab">Variação <span className="status wait">{variacao ? "escolhida" : "selecione uma"}</span></div>
            <div className="cp-chips" role="radiogroup" aria-label="Variação" {...radiosTeclado()}>
              {item.variacoes.map((v) => (
                <button key={v.item_id} type="button" role="radio" aria-checked={v.item_id === varId} className={`cp-chip ${v.item_id === varId ? "on" : !varId ? "pede" : ""}`} onClick={() => setVarId(v.item_id)} data-testid="campo-variacao">
                  {v.variacao}
                  {controla && saldoVendavel(v, hojeISO()) <= 0 && <small> · {Number(v.estoque) > 0 ? "vencido" : "sem estoque"}</small>}
                </button>
              ))}
            </div>
          </>
        )}

        {comLote && (
          <Suspense fallback={null}>
            <LoteDoProduto
              itemId={item.id}
              nome={item.nome}
              quantidade={linhaNoPedido?.quantidade ?? String(qtd)}
              lotes={linhaNoPedido ? linhaNoPedido.lotes : lotes}
              onLotes={(ls) => (linhaNoPedido ? carrinho.mudarLinha(item.id, "", { lotes: ls }) : setLotes(ls))}
            />
          </Suspense>
        )}

        <div className="cp-lab">Tabela de preço</div>
        <div role="radiogroup" aria-label="Tabela de preço" {...radiosTeclado(preco !== null)} className="cp-opts">
          {precos.map((p) => (
            <button key={p.tabela_id} type="button" role="radio" aria-checked={p.tabela_id === tabela?.tabela_id} className={`cp-opt ${p.tabela_id === tabela?.tabela_id ? "on" : ""}`} onClick={() => (setTabelaId(p.tabela_id), setPreco(null))} data-testid="campo-tabela">
              <span className="rd" aria-hidden="true" />
              <span className="tx">{p.nome}{p.padrao && <small>tabela padrão</small>}</span>
              <span className="v num">{brl(p.valor)}</span>
            </button>
          ))}
          {!precos.length && <p className="cp-vazio">Este produto não tem preço nesta loja.</p>}
        </div>
        {linha.promo && !exigeVariacao ? (
          <p className="cp-promo" data-testid="campo-folha-promo">
            <SeloPromo origem={linha.promo.origem} />
            <span><Cheio de={cheio} /><b className="num">{brl(total)}</b> em {rotulo(qtd)}</span>
          </p>
        ) : (
          !preco && !!promos?.promocoes?.length && <PrecoCondicional item={item} preco={precoTabela} promos={promos} />
        )}
        {preco && (
          <p className="cp-dica" data-testid="campo-preco-negociado">Preço ajustado na Conta da venda: <b className="num">{brl(parseNum(preco))}</b>{" "}
            <button type="button" className="cp-usa" onClick={() => setPreco(null)}>restaurar o preço da tabela</button>
          </p>
        )}

        {podeCusto && !exigeVariacao && me && <ContaResumo itemId={variacao?.item_id ?? item.id} preco={precoUsado} perfil={perfil} onAbrir={() => setConta(true)} />}
      </Sheet>
      {noCelular ? (
        // no celular, o visor de foto único do ERP
        ampliada && item.foto_id && (
          <Suspense fallback={null}>
            <VisorFoto fotos={[{ id: item.foto_id, titulo: item.nome }]} onFechar={() => setAmpliada(false)} />
          </Suspense>
        )
      ) : (
        <Sheet open={ampliada} title={`Foto de ${item.nome}`} onClose={() => setAmpliada(false)} wide>
          <div className="cp-foto-ampliada">
            <FotoProduto id={item.foto_id} nome={item.nome} w={640} reserva={320} cheia />
          </div>
        </Sheet>
      )}
      {conta && (
        <ContaSheet
          itemId={variacao?.item_id ?? item.id}
          nome={`${item.nome}${variacao ? ` · ${variacao.variacao}` : ""} · ${tabela?.nome ?? ""}`}
          preco={precoUsado}
          promo={promoConta}
          perfil={perfil}
          onPerfil={setPerfil}
          // «Usar» com o preço automático não é ajuste à mão: a linha continua recebendo a promoção
          onUsar={(p) => setPreco(parseNum(p) === parseNum(precoSemAjuste) ? null : p)}
          onClose={() => setConta(false)}
        />
      )}
    </>
  );
}
