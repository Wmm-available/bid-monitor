import { useEffect, useMemo, useState } from 'react'
import { Alert, App, Button, Card, Drawer, Empty, Input, Menu, Popconfirm, Select, Space, Table, Tag, Timeline } from 'antd'
import { api, errorText } from './api'
import type { Lot, LotStatus, Run, RunLog, RunMode, RunStatus } from './api'
import { SettingsEditor } from './settings'
import { AuditOutlined, BellOutlined, CloudServerOutlined, DeploymentUnitOutlined, DownloadOutlined, FileSearchOutlined, MailOutlined, MonitorOutlined } from '@ant-design/icons'

const sections = {
  results: '标讯结果', evidence: '证据复核', runs: '运行监控', subscription: '订阅配置',
  source: '平台配置', model: '模型与密钥', mail: '报表与邮件',
} as const
type Section = keyof typeof sections
const navIcons = {
  results: <FileSearchOutlined />, evidence: <AuditOutlined />, runs: <MonitorOutlined />,
  subscription: <BellOutlined />, source: <CloudServerOutlined />, model: <DeploymentUnitOutlined />, mail: <MailOutlined />,
}

const runLabels: Record<RunStatus, [label: string, color: string]> = {
  queued: ['排队中', 'default'], running: ['运行中', 'processing'], paused: ['已暂停', 'warning'],
  blocked: ['受阻', 'error'], partial: ['部分完成', 'warning'], completed: ['已完成', 'success'],
  failed: ['失败', 'error'], cancelled: ['已取消', 'default'],
}
const lotLabels: Record<LotStatus, [label: string, color: string]> = {
  hit: ['命中', 'success'], review: ['待复核', 'warning'], miss: ['未命中', 'default'],
}
const dateFormat = new Intl.DateTimeFormat('zh-CN', {
  dateStyle: 'short', timeStyle: 'short', timeZone: 'Asia/Shanghai', hour12: false,
})

function displayDate(value: string) {
  // 列表只有日期时保留原精度，避免 UTC 转换凭空增加 08:00。
  if (/^\d{4}-\d{2}-\d{2}$/.test(value)) return value
  const date = new Date(value)
  return value && !Number.isNaN(date.getTime()) && date.getUTCFullYear() > 1 ? dateFormat.format(date) : '—'
}

function sourceUrl(value: string) {
  try {
    const url = new URL(value)
    return ['https:', 'http:'].includes(url.protocol) ? url.href : undefined
  } catch {
    return undefined
  }
}

function RunTag({ status }: { status: RunStatus }) {
  const [label, color] = runLabels[status] ?? [status, 'default']
  return <Tag color={color}>{label}</Tag>
}

export function Workbench() {
  const { message } = App.useApp()
  const [section, setSection] = useState<Section>('results')
  const [runs, setRuns] = useState<Run[]>([])
  const [selectedId, setSelectedId] = useState<number>()
  const [lots, setLots] = useState<Lot[]>([])
  const [logs, setLogs] = useState<RunLog[]>([])
  const [liveEnabled, setLiveEnabled] = useState<boolean>()
  const [loading, setLoading] = useState(true)
  const [loadingDetail, setLoadingDetail] = useState(false)
  const [action, setAction] = useState('')
  const [failure, setFailure] = useState('')
  const [detailFailure, setDetailFailure] = useState('')
  const [revision, setRevision] = useState(0)
  const [query, setQuery] = useState('')
  const [lotStatus, setLotStatus] = useState<LotStatus | 'all'>('hit')
  const [lotId, setLotId] = useState<number>()
  const [reviewReason, setReviewReason] = useState('')
  const selected = runs.find((run) => run.id === selectedId)
  const active = selected?.status === 'running' || selected?.status === 'queued'
  const detailLot = lots.find((lot) => lot.id === lotId)

  useEffect(() => {
    if (section !== 'runs') return
    const controller = new AbortController()
    api.settings(controller.signal).then((data) => setLiveEnabled(data.live_enabled)).catch(() => {
      if (!controller.signal.aborted) setLiveEnabled(undefined)
    })
    return () => controller.abort()
  }, [section])

  useEffect(() => {
    const controller = new AbortController()
    setFailure('')
    api.runs(controller.signal).then((data) => {
      const list = data ?? []
      setRuns(list)
      setSelectedId((id) => list.some((run) => run.id === id) ? id : list[0]?.id)
    }).catch((error) => {
      if (!controller.signal.aborted) setFailure(errorText(error))
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false)
    })
    return () => controller.abort()
  }, [revision])

  // 批次切换时丢弃旧请求，防止旧批次覆盖当前结果。
  useEffect(() => {
    if (selectedId === undefined) return
    const controller = new AbortController()
    setLoadingDetail(true)
    setDetailFailure('')
    Promise.all([api.lots(selectedId, controller.signal), api.logs(selectedId, controller.signal)]).then(([rows, entries]) => {
      setLots(rows ?? [])
      setLogs(entries ?? [])
    }).catch((error) => {
      if (!controller.signal.aborted) setDetailFailure(errorText(error))
    }).finally(() => {
      if (!controller.signal.aborted) setLoadingDetail(false)
    })
    return () => controller.abort()
  }, [selectedId, selected?.status, selected?.page, selected?.lots, selected?.hits, selected?.reviews, selected?.gaps, revision])

  useEffect(() => {
    if (!active || selectedId === undefined) return
    const events = new EventSource(api.eventsUrl(selectedId))
    let poll: number | undefined
    events.onmessage = ({ data }) => {
      try {
        const update = JSON.parse(data) as Run
        if (update.id === selectedId) setRuns((list) => list.map((run) => run.id === update.id ? update : run))
      } catch {
        events.onerror?.(new Event('error'))
      }
    }
    // 事件流中断时退回轮询，结束或关闭页面时清理连接。
    events.onerror = () => {
      events.close()
      poll ??= window.setInterval(() => setRevision((value) => value + 1), 4000)
    }
    return () => {
      events.close()
      if (poll !== undefined) window.clearInterval(poll)
    }
  }, [active, selectedId])

  const selectRun = (id: number) => {
    if (id === selectedId) return
    setLots([])
    setLogs([])
    setLotId(undefined)
    setSelectedId(id)
  }

  const perform = async (name: string, fn: () => Promise<void>) => {
    setAction(name)
    try {
      await fn()
    } catch (error) {
      void message.error(errorText(error))
    } finally {
      setAction('')
    }
  }

  const start = (mode: RunMode) => perform(mode, async () => {
    const run = await api.start(mode)
    setRuns((list) => [run, ...list.filter((item) => item.id !== run.id)])
    selectRun(run.id)
    setSection('runs')
    void message.success('批次已建立')
  })

  const changeRun = (operation: 'pause' | 'resume') => perform(operation, async () => {
    if (!selected) return
    const updated = await api[operation](selected.id)
    setRuns((list) => list.map((run) => run.id === updated.id ? updated : run))
  })

  const review = (status: 'hit' | 'miss') => perform('review', async () => {
    if (!detailLot || !reviewReason.trim()) return
    await api.review(detailLot.id, status, reviewReason.trim())
    setLotId(undefined)
    setRevision((value) => value + 1)
    void message.success('复核结果已保存')
  })

  const report = () => perform('report', async () => {
    if (!selected) return
    const response = await fetch(api.reportUrl(selected.id))
    if (!response.ok) {
      const body = await response.json().catch(() => null)
      throw new Error(body?.error || `下载失败（HTTP ${response.status}）`)
    }
    const url = URL.createObjectURL(await response.blob())
    const link = document.createElement('a')
    link.href = url
    link.download = `标讯批次-${selected.id}.xlsx`
    link.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  })

  const shownLots = useMemo(() => {
    const needle = query.trim().toLowerCase()
    const status = section === 'evidence' ? 'review' : lotStatus
    return lots.filter((lot) => (status === 'all' || lot.status === status) &&
      [lot.lot_no, lot.title, lot.scope, lot.notice_title, lot.evidence].some((field) => field?.toLowerCase().includes(needle)))
  }, [lots, lotStatus, query, section])

  const demoButton = <Button type="primary" loading={action === 'demo'} disabled={Boolean(action)} onClick={() => void start('demo')}>运行演示</Button>
  const batchSelect = <Select aria-label="当前批次" className="batch-select" value={selectedId} onChange={selectRun} options={runs.map((run) => ({ value: run.id, label: `#${run.id} · ${run.mode === 'demo' ? '演示' : '正式'} · ${runLabels[run.status]?.[0] ?? run.status}` }))} />
  const initialEmpty = <Card><Empty description="当前没有运行批次"><Space direction="vertical">{demoButton}<span className="muted">演示使用合成数据，正式验收仅统计正式批次。</span></Space></Empty></Card>

  return <div className="shell">
    <aside className="sidebar">
      <div className="brand"><span className="brand-mark" aria-hidden="true">标</span><span>标讯工作台</span></div>
      <Menu mode="inline" selectedKeys={[section]} items={Object.entries(sections).map(([key, label]) => ({ key, label, icon: navIcons[key as Section] }))} onClick={({ key }) => { setSection(key as Section); setQuery('') }} />
    </aside>
    <main className="content">
      <header className="page-header">
        <div>
          <h1>{sections[section]}</h1>
          {selected && ['results', 'evidence'].includes(section) &&
            <div className="batch-info">{selected.mode === 'demo' ? '演示样本' : 'ESPIC 国家电投'} · {selected.keyword} · {displayDate(selected.start_at)} 至 {displayDate(selected.end_at)}（北京时间）</div>}
        </div>
        {['results', 'evidence', 'runs', 'mail'].includes(section) && selected && batchSelect}
      </header>
      {['results', 'evidence', 'runs', 'mail'].includes(section) && failure && <Alert type="error" showIcon message={failure} action={<Button onClick={() => setRevision((value) => value + 1)}>重试</Button>} />}
      {['results', 'evidence', 'runs', 'mail'].includes(section) && selected?.mode === 'demo' && <Alert type="info" showIcon message="演示批次使用合成数据，正式验收仅统计正式批次。" />}
      {['results', 'evidence', 'runs'].includes(section) && detailFailure && <Alert type="error" showIcon message={detailFailure} action={<Button onClick={() => setRevision((value) => value + 1)}>重试</Button>} />}

      {(section === 'results' || section === 'evidence') && <>
        {selected || loading ? <>
          {section === 'results' && selected && <div className="metrics">
            {[['公告', selected.notices], ['标段', selected.lots], ['命中', selected.hits], ['待复核', selected.reviews], ['采集缺口', selected.gaps]].map(([label, value]) => <Card key={label}><span>{label}</span><strong>{value}</strong></Card>)}
          </div>}
          {selected && (selected.gaps > 0 || ['blocked', 'partial', 'failed'].includes(selected.status)) && <Alert showIcon type="warning" message="本批次覆盖不完整" description={selected.message || '请通过运行监控查看进度与日志。'} />}
          <Card>
            <div className="toolbar">
              <Input.Search aria-label="搜索标段" placeholder="搜索标段、公告或证据" allowClear value={query} onChange={({ target }) => setQuery(target.value)} />
              {section === 'results' && <Select aria-label="判定筛选" value={lotStatus} onChange={setLotStatus} options={[{ value: 'all', label: '全部判定' }, ...Object.entries(lotLabels).map(([value, [label]]) => ({ value, label }))]} />}
              {section === 'results' && selected && <Button className="export" icon={<DownloadOutlined />} loading={action === 'report'} disabled={active || Boolean(action)} onClick={() => void report()}>导出整批 Excel</Button>}
            </div>
            <Table rowKey="id" loading={loading || loadingDetail} dataSource={shownLots} scroll={{ x: 850 }} pagination={{ pageSize: 10, hideOnSinglePage: true }} columns={[
              { title: '分标 / 包号', dataIndex: 'lot_no', width: 140, render: (value: string) => value || '—' },
              { title: '标段与公告', render: (_, lot) => <><Button className="lot-link" type="link" onClick={() => { setLotId(lot.id); setReviewReason('') }}>{lot.title || '标段名称待核实'}</Button><div className="muted">{lot.notice_title}</div></> },
              { title: '判定', dataIndex: 'status', width: 110, render: (value: LotStatus) => <Tag color={lotLabels[value]?.[1]}>{lotLabels[value]?.[0] ?? value}</Tag> },
              { title: '证据位置', dataIndex: 'location', width: 170, render: (value: string) => value || '—' },
              { title: '发布日期', dataIndex: 'published', width: 135, render: displayDate },
            ]} />
          </Card>
        </> : !failure && initialEmpty}
      </>}

      {section === 'runs' && <>
        <Card><Space wrap>{demoButton}<Popconfirm title="启动正式 ESPIC 采集？" description={liveEnabled === false ? '正式采集未启用，此任务将标记为受阻。' : '正式批次会访问已启用的站点。'} okText="启动" onConfirm={() => start('live')}><Button loading={action === 'live'} disabled={Boolean(action)}>启动正式采集</Button></Popconfirm><Button onClick={() => setRevision((value) => value + 1)}>刷新</Button></Space></Card>
        {liveEnabled === false && <Alert type="warning" showIcon message="ESPIC 正式采集未启用，正式任务将标记为受阻。" />}
        {selected ? <>
          <Card title={<Space>批次 #{selected.id}<RunTag status={selected.status} /></Space>} extra={<Space>
            {active && <Button disabled={Boolean(action)} loading={action === 'pause'} onClick={() => void changeRun('pause')}>暂停</Button>}
            {['paused', 'blocked', 'partial', 'failed'].includes(selected.status) && <Button disabled={Boolean(action)} loading={action === 'resume'} onClick={() => void changeRun('resume')}>恢复</Button>}
          </Space>}>
            <dl className="run-fields"><div><dt>时间范围（北京时间）</dt><dd>{displayDate(selected.start_at)} 至 {displayDate(selected.end_at)}</dd></div><div><dt>关键词</dt><dd>{selected.keyword || '—'}</dd></div><div><dt>进度</dt><dd>列表第 {selected.page} 页 · {selected.notices} 条公告 · {selected.details} 条详情 · {selected.gaps} 处缺口</dd></div><div><dt>状态说明</dt><dd>{selected.message || '—'}</dd></div></dl>
          </Card>
          <Card title="运行日志" loading={loadingDetail}>
            {logs.length ? <Timeline items={logs.map((entry) => ({ children: <><span className="muted">{displayDate(entry.created_at)}</span> <span>{entry.message}</span></> }))} /> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无运行日志" />}
          </Card>
        </> : !loading && !failure && <Card><Empty description="启动演示后可查看运行进度" /></Card>}
      </>}

      {(section === 'subscription' || section === 'source' || section === 'model' || section === 'mail') && <>
        {section === 'mail' && (selected ? <Card title={`批次 #${selected.id} 报表`}>
          <Space wrap><Button type="primary" loading={action === 'report'} disabled={Boolean(action)} onClick={() => void report()}>下载 Excel</Button><Button loading={action === 'mail'} disabled={Boolean(action)} onClick={() => void perform('mail', async () => { const result = await api.mailTest(selected.id); void message.success(result.message) })}>模拟投递</Button></Space>
        </Card> : !loading && !failure && initialEmpty)}
        <SettingsEditor key={section} page={section} />
      </>}
    </main>
    <Drawer title="标段证据" open={Boolean(detailLot)} onClose={() => setLotId(undefined)} width={520}>
      {detailLot && <>
        <h2>{detailLot.title || '标段名称待核实'}</h2>
        <p className="muted">{detailLot.notice_title}</p>
        <dl className="run-fields">
          <div><dt>包号</dt><dd>{detailLot.lot_no || '—'}</dd></div>
          <div><dt>采购范围</dt><dd>{detailLot.scope || '—'}</dd></div>
          <div><dt>证据位置</dt><dd>{detailLot.location || '—'}</dd></div>
          <div><dt>判定理由</dt><dd>{detailLot.reason || '—'}</dd></div>
        </dl>
        {detailLot.evidence && <blockquote>{detailLot.evidence}</blockquote>}
        {sourceUrl(detailLot.url) && <p><a href={sourceUrl(detailLot.url)} target="_blank" rel="noopener noreferrer">打开原公告</a></p>}
        {detailLot.status === 'review' && <Space direction="vertical" className="review-controls">
          <Input.TextArea rows={3} value={reviewReason} aria-label="复核理由" placeholder="填写复核理由" onChange={({ target }) => setReviewReason(target.value)} />
          <Space><Button type="primary" loading={action === 'review'} disabled={Boolean(action) || !reviewReason.trim()} onClick={() => void review('hit')}>确认命中</Button><Button disabled={Boolean(action) || !reviewReason.trim()} onClick={() => void review('miss')}>排除标段</Button></Space>
        </Space>}
      </>}
    </Drawer>
  </div>
}
