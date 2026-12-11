import { useMemo } from 'react'
import { AgGridReact } from 'ag-grid-react'
import { AllCommunityModule, ModuleRegistry, type ColDef, type RowClickedEvent } from 'ag-grid-community'

ModuleRegistry.registerModules([AllCommunityModule])

/** Typed AG Grid wrapper. Rows are virtualised by AG Grid (fixed height, only visible rows are in the DOM). */
export function Grid<T>({ rows, columns, label, onRowClicked, height = 360, getRowId }: {
  rows: T[]
  columns: ColDef<T>[] // define outside render or memoize
  label: string
  onRowClicked?: (row: T) => void
  height?: number
  getRowId?: (row: T) => string
}) {
  const defaultColDef = useMemo<ColDef<T>>(() => ({ sortable: true, resizable: true, flex: 1, minWidth: 100 }), [])
  return (
    <div style={{ height }} role="region" aria-label={label}>
      <AgGridReact<T>
        rowData={rows}
        columnDefs={columns}
        defaultColDef={defaultColDef}
        onRowClicked={onRowClicked ? (e: RowClickedEvent<T>) => { if (e.data) onRowClicked(e.data) } : undefined}
        getRowId={getRowId ? (p) => getRowId(p.data) : undefined}
        rowBuffer={10}
        overlayNoRowsTemplate="Nothing to show"
      />
    </div>
  )
}
