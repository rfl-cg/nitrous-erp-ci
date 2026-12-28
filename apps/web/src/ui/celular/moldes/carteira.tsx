// «Minha carteira»: a ListaAZ com 5.000 nomes, vindos de um servidor de mentira que pagina por posição (`?local=1` usa a
// lista inteira no aparelho). É o mesmo contrato `FonteAZ` que o CEL-05 vai preencher.
import { Microphone } from "@phosphor-icons/react";
import { useSearch } from "@tanstack/react-router";
import { useMemo, useState } from "react";
import { numeroAte } from "../../../lib/numeros";
import { semAcento } from "../../../lib/texto";
import { Button, Empty } from "../../ui";
import { fonteLocal, type FonteAZ } from "../az";
import { BarraInferior } from "../Barra";
import { Linha } from "../Linha";
import { ListaAZ } from "../ListaAZ";
import { BuscaCelular } from "../ListaCelular";
import { Tela } from "../Tela";
import { Topo } from "../Topo";
import { CARTEIRA, type Cliente } from "./dados";
import { lugares } from "./lugares";
import { useIr, useVoltar } from "./navegar";

const POR_PAGINA = 100;
const ATRASO_MS = 700;
// o que numa tela de verdade fica no cache da consulta: as páginas recebidas continuam ali quando a pessoa volta
const recebidas = new Set<number>();
const pedidas = new Set<number>();

const nada = () => undefined;
const nomeDe = (c: Cliente) => c.nome;

export function CenaCarteira() {
  const ir = useIr();
  const voltar = useVoltar();
  const { local } = useSearch({ strict: false }) as { local?: number };
  const [busca, setBusca] = useState("");
  const [chegadas, setChegadas] = useState(() => recebidas.size);

  const achados = useMemo(() => {
    const termo = semAcento(busca.trim());
    return termo ? CARTEIRA.filter((c) => semAcento(c.nome).includes(termo)) : CARTEIRA;
  }, [busca]);
  const inteira = useMemo(() => fonteLocal(achados, nomeDe), [achados]);

  // com busca ou `?local=1`, tudo no aparelho; sem isso, o «servidor» entrega uma página de cada vez
  const paginada = !local && !busca.trim();
  const fonte: FonteAZ<Cliente> = paginada
    ? {
        letras: inteira.letras,
        item: (i) => (recebidas.has(Math.floor(i / POR_PAGINA)) ? inteira.item(i) : undefined),
        precisa: (de, ate) => {
          for (let p = Math.floor(de / POR_PAGINA); p <= Math.floor((ate - 1) / POR_PAGINA); p++) {
            if (pedidas.has(p)) continue;
            pedidas.add(p);
            window.setTimeout(() => setChegadas(recebidas.add(p).size), ATRASO_MS); // debounce:ok é a demora de mentira do servidor
          }
        },
      }
    : inteira;

  return (
    <Tela nome="carteira" topo={<Topo titulo="Minha carteira" subtitulo={`${numeroAte(achados.length, 0)} clientes`} aoVoltar={voltar} />} rodape={<BarraInferior lugares={lugares("vendedor", ir)} />}>
      {/* botão de conferência do lugar `ditado`: sem voz; o de verdade é o das sugestões (sugestoes-63) */}
      <BuscaCelular rotulo="Buscar cliente" valor={busca} aoMudar={setBusca} ditado={<button type="button" className="cel-topo-bt" aria-label="Ditar a busca" onClick={() => setBusca("Álvaro")}><Microphone aria-hidden="true" /></button>} />
      <p className="sr-only" data-testid="paginas-recebidas">{chegadas}</p>
      <ListaAZ
        fonte={fonte}
        consulta={{ isLoading: false, isError: false, data: achados, error: null, refetch: nada }}
        oque="os clientes"
        rotulo="Clientes"
        vazio={<Empty title="Nenhum cliente encontrado" text="Altere a busca." action={<Button onClick={() => setBusca("")}>Limpar busca</Button>} />}
        chave={(c) => c.id}
        marca={() => null}
        linha={(c) => <Linha titulo={c.nome} secundaria={c.cidade} seta aoTocar={() => ir("ficha")} testid="cliente" />}
      />
    </Tela>
  );
}
