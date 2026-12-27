// O chip «Produto: nome» dos filtros de compras e cotações: o mesmo desenho do `FornecedorFiltro`, buscando nos itens.
import { X } from "@phosphor-icons/react";
import { buscarItens } from "../lib/listas-apoio";
import { BuscaCampo } from "./BuscaCampo";
import { ChipFiltro } from "./ChipFiltro";
import { CelulaProduto } from "./LinhaProduto";
import { PessoaSugerida } from "./Sugestao";

export function ItemFiltro({ rotulo = "Produto", tipo, valor, nome, aoEscolher, aoLimpar }: { rotulo?: string; tipo?: "produto" | "servico"; valor?: string; nome?: string; aoEscolher: (i: { id: string; nome: string }) => void; aoLimpar: () => void }) {
  return (
    <ChipFiltro rotulo={rotulo} ativo={!!valor} texto={nome}>
      {(fechar) => (
        <div style={{ padding: 6, width: 280 }}>
          <BuscaCampo
            label={`Buscar ${rotulo.toLowerCase()}`}
            placeholder="Nome ou código"
            buscar={(q, sinal) => buscarItens(q, tipo, undefined, sinal)}
            render={(s, q) => <CelulaProduto foto={s.foto_id}><PessoaSugerida nome={s.nome} documento={s.codigo} q={q} /></CelulaProduto>}
            onPick={(s) => (aoEscolher({ id: s.id, nome: s.nome }), fechar())}
          />
          {valor && (
            <button className="it" onClick={() => (aoLimpar(), fechar())}>
              <X className="ic" />
              Limpar
            </button>
          )}
        </div>
      )}
    </ChipFiltro>
  );
}
