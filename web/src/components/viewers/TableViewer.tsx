import { ArrowDown, ArrowUp, ArrowUpDown, Download, Search, Table as TableIcon } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import {
  detectTableSubkind,
  filterAndSortTableRows,
  parseDelimitedText,
  type TableSortDirection,
} from '../../lib/artifacts'

interface SheetModel {
  name: string
  headers: string[]
  rows: string[][]
}

interface TableViewerProps {
  url: string
  filename?: string
  mime?: string
  inlineContent?: string
  compact?: boolean
  fillHeight?: boolean
}

const PAGE_STEP = 200

function formatCellValue(v: unknown): string {
  if (v === null || v === undefined) {
    return ''
  }
  if (v instanceof Date) {
    return v.toISOString().replace('T', ' ').slice(0, 19)
  }
  return String(v)
}

/**
 * 统一表格查看器（CSV / TSV / Excel .xlsx）：
 * - CSV / TSV 直接走内置纯 JS RFC-4180 解析器，零第三方依赖；
 * - 只有当打开 .xlsx 文件时才动态 import('read-excel-file/browser')，实现真正的按格式细粒度懒加载；
 * - 支持多 Sheet 页签切换、全文筛选、列排序、表头吸顶与原始文本切换。
 */
export function TableViewer({
  url,
  filename,
  mime,
  inlineContent,
  compact = false,
  fillHeight = false,
}: TableViewerProps) {
  const subkind = useMemo(() => detectTableSubkind(filename, mime), [filename, mime])
  const [sheets, setSheets] = useState<SheetModel[]>([])
  const [rawText, setRawText] = useState<string>('')
  const [activeSheetIdx, setActiveSheetIdx] = useState(0)
  const [showRaw, setShowRaw] = useState(false)
  const [query, setQuery] = useState('')
  const [sortCol, setSortCol] = useState<number | null>(null)
  const [sortDir, setSortDir] = useState<TableSortDirection>(null)
  const [visibleLimit, setVisibleLimit] = useState(PAGE_STEP)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    setActiveSheetIdx(0)
    setShowRaw(false)
    setQuery('')
    setSortCol(null)
    setSortDir(null)
    setVisibleLimit(PAGE_STEP)

    if (subkind === 'xls') {
      setSheets([])
      setRawText('')
      setError(null)
      setLoading(false)
      return
    }

    if (inlineContent !== undefined && (subkind === 'csv' || subkind === 'tsv')) {
      const parsed = parseDelimitedText(inlineContent, filename)
      setRawText(inlineContent)
      setSheets([{ name: subkind.toUpperCase(), headers: parsed.headers, rows: parsed.rows }])
      setError(null)
      setLoading(false)
      return
    }

    if (!url) {
      setError('表格地址不可用')
      return
    }

    let cancelled = false
    setLoading(true)
    setError(null)

    const load = async () => {
      const resp = await fetch(url, { credentials: 'same-origin' })
      if (!resp.ok) {
        throw new Error(`加载表格失败（HTTP ${resp.status}）`)
      }
      if (subkind === 'csv' || subkind === 'tsv') {
        const text = await resp.text()
        if (cancelled) {
          return
        }
        const parsed = parseDelimitedText(text, filename)
        setRawText(text)
        setSheets([{ name: subkind.toUpperCase(), headers: parsed.headers, rows: parsed.rows }])
        return
      }

      // 仅在真正打开 .xlsx 时才动态加载 Excel 解析块
      const blob = await resp.blob()
      const mod = await import('read-excel-file/browser')
      const readXlsxFile = mod.default
      const parsedSheets = await readXlsxFile(blob)
      if (cancelled) {
        return
      }
      const normalized: SheetModel[] = parsedSheets.map((s, idx) => {
        const allRows = (s.data ?? []).map((r) => (r ?? []).map(formatCellValue))
        const nonEmpty = allRows.filter((r) => r.some((c) => c.trim() !== ''))
        if (nonEmpty.length === 0) {
          return { name: s.sheet || `Sheet ${idx + 1}`, headers: [], rows: [] }
        }
        const colCount = nonEmpty.reduce((m, r) => Math.max(m, r.length), 0)
        const padRow = (r: string[]) => {
          const out = r.slice()
          while (out.length < colCount) {
            out.push('')
          }
          return out
        }
        const headers = padRow(nonEmpty[0]).map((h, i) => (h.trim() ? h.trim() : `列 ${i + 1}`))
        const rows = nonEmpty.slice(1).map(padRow)
        return {
          name: s.sheet || `Sheet ${idx + 1}`,
          headers,
          rows,
        }
      })
      setRawText('')
      setSheets(normalized)
    }

    void load()
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : '解析表格失败')
        }
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false)
        }
      })

    return () => {
      cancelled = true
    }
  }, [url, filename, subkind, inlineContent])

  const activeSheet = sheets[activeSheetIdx] ?? sheets[0]

  const processedRows = useMemo(() => {
    if (!activeSheet) {
      return []
    }
    return filterAndSortTableRows(activeSheet.rows, query, sortCol, sortDir)
  }, [activeSheet, query, sortCol, sortDir])

  const handleSort = (colIdx: number) => {
    if (sortCol !== colIdx) {
      setSortCol(colIdx)
      setSortDir('asc')
      return
    }
    if (sortDir === 'asc') {
      setSortDir('desc')
      return
    }
    setSortCol(null)
    setSortDir(null)
  }

  if (subkind === 'xls') {
    return (
      <div className="flex flex-wrap items-center justify-between gap-3 p-4 text-xs">
        <div className="space-y-1">
          <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
            旧版二进制 `.xls` 格式暂不支持浏览器内直解
          </div>
          <div style={{ color: 'var(--askify-muted)' }}>
            推荐转换为 `.xlsx` 或 `.csv` 获得页内表格筛选与排序，或直接下载查看。
          </div>
        </div>
        {url && (
          <a
            href={url}
            download={filename || 'spreadsheet.xls'}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1.5 rounded-md border px-3 py-1.5 font-medium"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-text)',
            }}
          >
            <Download className="h-3.5 w-3.5" />
            下载文件
          </a>
        )}
      </div>
    )
  }

  if (loading) {
    return (
      <div className="flex items-center gap-2 p-4 text-xs" style={{ color: 'var(--askify-muted)' }}>
        <TableIcon className="h-4 w-4 animate-pulse" />
        <span>正在解析{subkind === 'xlsx' ? ' Excel 工作簿' : '表格数据'}…</span>
      </div>
    )
  }

  if (error) {
    return (
      <div className="p-4 text-xs" style={{ color: 'var(--askify-negative)' }}>
        {error}
      </div>
    )
  }

  if (!activeSheet || activeSheet.headers.length === 0) {
    return (
      <div className="p-4 text-xs" style={{ color: 'var(--askify-muted)' }}>
        表格为空或未检测到有效数据行
      </div>
    )
  }

  const visibleRows = processedRows.slice(0, visibleLimit)

  return (
    <div className={fillHeight ? 'flex min-h-0 flex-1 flex-col' : 'flex flex-col'}>
      {/* 顶部工具条：Sheet 切换 + 过滤 + 原始文本切换 */}
      <div
        className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-1.5 text-xs"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          {sheets.length > 1 && (
            <div className="flex flex-wrap items-center gap-1">
              {sheets.map((s, idx) => {
                const active = idx === activeSheetIdx
                return (
                  <button
                    key={`${s.name}-${idx}`}
                    type="button"
                    onClick={() => {
                      setActiveSheetIdx(idx)
                      setSortCol(null)
                      setSortDir(null)
                      setVisibleLimit(PAGE_STEP)
                    }}
                    className="rounded border px-2 py-0.5 text-[0.74rem] transition-colors"
                    style={{
                      borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                      background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                      color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                      fontWeight: active ? 600 : 400,
                    }}
                  >
                    {s.name}
                  </button>
                )
              })}
            </div>
          )}
          <span
            className="font-mono-tabular text-[0.74rem]"
            style={{ color: 'var(--askify-muted)' }}
          >
            {processedRows.length === activeSheet.rows.length
              ? `${activeSheet.rows.length} 行 × ${activeSheet.headers.length} 列`
              : `命中 ${processedRows.length} / ${activeSheet.rows.length} 行`}
          </span>
        </div>

        <div className="flex items-center gap-1.5">
          {!showRaw && (
            <div
              className="flex h-6 items-center gap-1 rounded border px-1.5"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              <Search className="h-3 w-3 shrink-0" style={{ color: 'var(--askify-muted)' }} />
              <input
                type="text"
                value={query}
                onChange={(e) => {
                  setQuery(e.target.value)
                  setVisibleLimit(PAGE_STEP)
                }}
                placeholder="筛选单元格…"
                className="w-28 bg-transparent text-[0.74rem] outline-none sm:w-36"
                style={{ color: 'var(--askify-text)' }}
              />
            </div>
          )}
          {rawText && (
            <button
              type="button"
              onClick={() => setShowRaw((v) => !v)}
              className="rounded border px-2 py-0.5 text-[0.72rem] transition-colors"
              style={{
                borderColor: showRaw ? 'var(--askify-accent)' : 'var(--askify-border)',
                background: showRaw ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                color: showRaw ? 'var(--askify-accent)' : 'var(--askify-muted)',
              }}
            >
              {showRaw ? '表格视图' : '原文'}
            </button>
          )}
        </div>
      </div>

      {showRaw ? (
        <pre
          className={`font-mono-tabular m-0 overflow-auto p-3 text-xs leading-relaxed ${
            fillHeight ? 'min-h-0 flex-1' : compact ? 'max-h-72' : 'max-h-[480px]'
          }`}
          style={{ background: 'var(--askify-raised)', color: 'var(--askify-text)' }}
        >
          <code>{rawText}</code>
        </pre>
      ) : (
        <div
          className={`overflow-auto ${
            fillHeight ? 'min-h-0 flex-1' : compact ? 'max-h-72' : 'max-h-[480px]'
          }`}
        >
          <table className="w-full border-collapse text-left text-xs">
            <thead>
              <tr>
                <th
                  className="font-mono-tabular sticky top-0 z-10 w-10 border-b border-r px-2 py-1.5 text-center text-[0.7rem]"
                  style={{
                    background: 'var(--askify-raised)',
                    borderColor: 'var(--askify-border)',
                    color: 'var(--askify-muted)',
                  }}
                >
                  #
                </th>
                {activeSheet.headers.map((h, colIdx) => {
                  const isSorted = sortCol === colIdx && sortDir !== null
                  return (
                    <th
                      key={`${h}-${colIdx}`}
                      className="sticky top-0 z-10 border-b border-r p-0 font-semibold"
                      style={{
                        background: 'var(--askify-raised)',
                        borderColor: 'var(--askify-border)',
                        color: isSorted ? 'var(--askify-accent)' : 'var(--askify-text)',
                      }}
                    >
                      <button
                        type="button"
                        onClick={() => handleSort(colIdx)}
                        className="flex w-full items-center justify-between gap-1.5 whitespace-nowrap px-2.5 py-1.5 text-left hover:opacity-85"
                        title="点击按此列排序"
                      >
                        <span className="truncate">{h}</span>
                        {isSorted ? (
                          sortDir === 'asc' ? (
                            <ArrowUp className="h-3 w-3 shrink-0" />
                          ) : (
                            <ArrowDown className="h-3 w-3 shrink-0" />
                          )
                        ) : (
                          <ArrowUpDown className="h-3 w-3 shrink-0 opacity-35" />
                        )}
                      </button>
                    </th>
                  )
                })}
              </tr>
            </thead>
            <tbody>
              {visibleRows.length === 0 ? (
                <tr>
                  <td
                    colSpan={activeSheet.headers.length + 1}
                    className="px-4 py-8 text-center text-xs"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    没有匹配的行数据
                  </td>
                </tr>
              ) : (
                visibleRows.map((row, rowIdx) => (
                  <tr
                    key={rowIdx}
                    className="border-b transition-colors hover:bg-black/[0.025] dark:hover:bg-white/[0.03]"
                    style={{ borderColor: 'var(--askify-rule)' }}
                  >
                    <td
                      className="font-mono-tabular border-r px-2 py-1 text-center text-[0.7rem]"
                      style={{
                        borderColor: 'var(--askify-rule)',
                        color: 'var(--askify-muted)',
                        background: 'var(--askify-surface)',
                      }}
                    >
                      {rowIdx + 1}
                    </td>
                    {row.map((cell, cIdx) => (
                      <td
                        key={cIdx}
                        className="max-w-[320px] truncate border-r px-2.5 py-1.5 align-top"
                        style={{
                          borderColor: 'var(--askify-rule)',
                          color: 'var(--askify-text)',
                        }}
                        title={cell}
                      >
                        {cell}
                      </td>
                    ))}
                  </tr>
                ))
              )}
            </tbody>
          </table>

          {visibleRows.length < processedRows.length && (
            <div
              className="flex items-center justify-center border-t py-2 text-xs"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              <button
                type="button"
                onClick={() => setVisibleLimit((n) => n + PAGE_STEP)}
                className="rounded-md border px-3 py-1 font-medium hover:opacity-85"
                style={{
                  borderColor: 'var(--askify-accent)',
                  background: 'var(--askify-accent-soft)',
                  color: 'var(--askify-accent)',
                }}
              >
                继续加载更多行（当前 {visibleRows.length} / {processedRows.length}）
              </button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}
