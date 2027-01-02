// Estados dos moldes do celular (CEL-02). O que já existe serve direto e não ganha cópia:
// vazio que ensina = `Empty` (ui/ui); erro com «Tentar de novo» = `ErroCarregar` e a escada toda = `CorpoDaLista`;
// atualização que falhou = `AvisoAtualizar`; gravando = `carregando` do `Button`. Aqui só o que faltava.
import { WifiSlash } from "@phosphor-icons/react";
import "./celular.css";
import "./estados.css";

/** Carregando uma lista: as linhas em cinza, no formato do que vai chegar. */
export function EsqueletoLista({ linhas = 4 }: { linhas?: number }) {
  return (
    <div className="cel-cartao" aria-busy="true">
      <span className="sr-only" role="status">
        Carregando
      </span>
      {Array.from({ length: linhas }, (_, i) => (
        <div key={i} className="cel-esqueleto" aria-hidden="true">
          <span className="skeleton" />
          <span className="skeleton" />
        </div>
      ))}
    </div>
  );
}

/** Sem internet: o que continua valendo na tela e o que espera a conexão. */
export function SemConexao({ atualizadoEm, detalhe, aoTentar }: { aoTentar?: () => void; /** hora dos dados na tela («9:38») */ atualizadoEm?: string; /** «Pagamentos disponíveis após a reconexão.» */ detalhe?: string }) {
  const texto = [atualizadoEm && `Dados atualizados às ${atualizadoEm}.`, detalhe].filter(Boolean).join(" ");
  return (
    <div className="cel-sem-conexao" role="status">
      <WifiSlash aria-hidden="true" />
      <div>
        <p>Sem conexão com a internet</p>
        {texto && <small>{texto}</small>}
        {aoTentar && <button type="button" className="cel-link" onClick={aoTentar}>Tentar novamente</button>}
      </div>
    </div>
  );
}
