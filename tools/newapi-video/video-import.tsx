import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'

type Provider = 'yx' | 'bobby'
type Offer = {
  icon: string
  description: string
  id: string
  unit: 'task' | 'second'
  costs: Record<string, number>
  issue?: string
}
type Saved = {
  id: string
  alias: string
  unit: string
  prices: Record<string, number>
}
type Preview = {
  revision: string
  metadata: Record<string, Pick<Offer, 'icon' | 'description'>>
  rows: Offer[]
  saved: Saved[]
}
type Draft = Offer & {
  alias: string
  selected: boolean
  existing: boolean
  prices: Record<string, string>
}
const names = { yx: '宇熙', bobby: 'Bobby' }

function markedPrice(cost: number, rate: string) {
  const value = cost * Number(rate) * 1.3
  return Number.isFinite(value) && value > 0
    ? String(Number(value.toFixed(8)))
    : ''
}

export function VideoImport({channelId, baseUrl, disabled, onSaved}: {channelId: number; baseUrl: string; disabled: boolean; onSaved: () => void}) {
  const client = useQueryClient()
  const origin = baseUrl.replace(/\/+$/, '')
  const provider = origin === 'https://yuxibox.xyz' ? 'yx' : origin === 'https://newapi.bobby707.xyz' ? 'bobby' : null
  const [preview, setPreview] = useState<Preview | null>(null)
  const [rows, setRows] = useState<Draft[]>([])
  const [rate, setRate] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const currency = provider === 'yx' ? 'CNY' : 'MDL'
  const selected = rows.filter((row) => row.selected)

  async function load(source: Provider) {
    setBusy(true)
    setError('')
    try {
      const { data } = await api.get(`/api/option/video-import/${channelId}`)
      if (!data.success) throw new Error(data.message)
      const result: Preview = data.data
      setRows(
        result.rows.map((offer) => {
          const saved = result.saved.find((row) => row.id === offer.id)
          return {
            ...offer,
            ...(saved ? result.metadata[saved.alias] : {}),
            selected: false,
            existing: !!saved,
            alias: saved?.alias ?? `${source}-${offer.id}`,
            prices: Object.fromEntries(
              Object.keys(offer.costs ?? {}).map((label) => [
                label,
                saved?.unit === offer.unit && saved.prices[label] !== undefined
                  ? String(saved.prices[label])
                  : '',
              ])
            ),
          }
        })
      )
      setRate('')
      setPreview(result)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '拉取失败')
    } finally {
      setBusy(false)
    }
  }

  function change(id: string, patch: Partial<Draft>) {
    setRows((current) =>
      current.map((row) => (row.id === id ? { ...row, ...patch } : row))
    )
  }

  async function apply() {
    if (!preview) return
    setError('')
    setBusy(true)
    try {
      const updates = selected.map((row) => {
        const prices = Object.fromEntries(
          Object.entries(row.prices).map(([label, value]) => [
            label,
            Number(value),
          ])
        )
        if (
          !row.alias.trim() ||
          Object.values(prices).some(
            (price) => !Number.isFinite(price) || price <= 0
          )
        )
          throw new Error(`请填写 ${row.id} 的对外名称和各档正数售价`)
        return { id: row.id, alias: row.alias.trim(), unit: row.unit, prices }
      })
      const { data } = await api.post(`/api/option/video-import/${channelId}`, {
        revision: preview.revision,
        rows: updates,
        metadata: Object.fromEntries(selected.map(({id, icon, description}) => [id, {icon, description}])),
      })
      if (!data.success) throw new Error(data.message)
      setPreview(null)
      onSaved()
      toast.success(`已保存 ${data.data.applied} 个视频模型`)
      await client.invalidateQueries()
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存失败')
    } finally {
      setBusy(false)
    }
  }

  if (!provider) return null
  return (
    <>
        <Button
          type='button'
          variant='outline'
          disabled={busy || disabled}
          title={disabled ? '请先保存渠道配置' : undefined}
          onClick={() => void load(provider)}
        >
          {busy && !preview ? '正在拉取…' : '更新视频模型'}
        </Button>
      <Dialog
        open={!!preview}
        onOpenChange={(open) => {
          if (!open && !busy) setPreview(null)
        }}
      >
        <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-4xl'>
          <DialogHeader>
            <DialogTitle>{names[provider]} · 更新视频模型</DialogTitle>
            <DialogDescription>
              渠道 #{channelId} · 勾选要新增或更新的视频模型。
            </DialogDescription>
          </DialogHeader>
          <div className='flex flex-wrap items-end gap-2'>
            <label>
              每 1 {currency} 目录成本折合 USD
              <Input
                type='number'
                min='0'
                step='any'
                value={rate}
                onChange={(event) => setRate(event.target.value)}
              />
            </label>
            <Button
              variant='outline'
              disabled={busy || !selected.length || !(Number(rate) > 0)}
              onClick={() =>
                setRows((current) =>
                  current.map((row) =>
                    row.selected
                      ? {
                          ...row,
                          prices: Object.fromEntries(
                            Object.entries(row.costs).map(([label, cost]) => [
                              label,
                              markedPrice(cost, rate),
                            ])
                          ),
                        }
                      : row
                  )
                )
              }
            >
              所选按成本加价 30%
            </Button>
          </div>
          {!rows.length && <p>当前渠道没有可用的视频模型。</p>}
          {rows.map((row) => (
            <fieldset
              key={row.id}
              disabled={busy || !!row.issue}
              className='space-y-2 rounded-md border p-3'
            >
              <label className='flex items-center gap-2'>
                <input
                  type='checkbox'
                  checked={row.selected}
                  onChange={(event) =>
                    change(row.id, { selected: event.target.checked })
                  }
                />
                {row.id} · {row.existing ? '更新' : '新增'}
              </label>
              {row.issue ? (
                <p>{row.issue}</p>
              ) : (
                row.selected && (
                  <>
                    <label>
                      对外模型名
                      <Input
                        value={row.alias}
                        onChange={(event) =>
                          change(row.id, { alias: event.target.value })
                        }
                      />
                    </label>
                    <label>模型描述<textarea className='block w-full rounded-md border p-2' value={row.description} onChange={(event) => change(row.id, {description: event.target.value})} /></label>
                    <label>模型图标<Input value={row.icon} onChange={(event) => change(row.id, {icon: event.target.value})} /></label>
                    <div className='grid grid-cols-2 gap-2'>
                      {Object.entries(row.costs).map(([label, cost]) => (
                        <label key={label}>
                          {label} · 成本 {cost} {currency}/
                          {row.unit === 'second' ? '秒' : '条'}
                          <Input
                            aria-label={`${label} USD 售价`}
                            placeholder={`USD/${row.unit === 'second' ? '秒' : '条'}`}
                            type='number'
                            min='0'
                            step='any'
                            value={row.prices[label]}
                            onChange={(event) =>
                              change(row.id, {
                                prices: {
                                  ...row.prices,
                                  [label]: event.target.value,
                                },
                              })
                            }
                          />
                        </label>
                      ))}
                    </div>
                  </>
                )
              )}
            </fieldset>
          ))}
          {error && <p role='alert'>{error}</p>}
          <DialogFooter>
            <Button
              variant='outline'
              disabled={busy}
              onClick={() => setPreview(null)}
            >
              取消
            </Button>
            <Button
              disabled={busy || !selected.length}
              onClick={() => void apply()}
            >
              保存所选模型（{selected.length}）
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
