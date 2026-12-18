import { useEffect, useState } from 'react'
import { Alert, App, Button, Card, Form, Input, InputNumber, Space, Spin, Switch, Tag } from 'antd'
import { api, errorText } from './api'
import type { Settings } from './api'

export type SettingsPage = 'subscription' | 'source' | 'model' | 'mail'

export function SettingsEditor({ page }: { page: SettingsPage }) {
  const [form] = Form.useForm<Settings>()
  const [settings, setSettings] = useState<Settings>()
  const [failure, setFailure] = useState('')
  const [reload, setReload] = useState(0)
  const [busy, setBusy] = useState(false)
  const [testing, setTesting] = useState(false)
  const { message } = App.useApp()

  useEffect(() => {
    const controller = new AbortController()
    api.settings(controller.signal).then(setSettings).catch((error) => {
      if (!controller.signal.aborted) setFailure(errorText(error))
    })
    return () => controller.abort()
  }, [reload])

  const save = async (values: Partial<Settings>) => {
    if (!settings) return
    setBusy(true)
    try {
      const latest = await api.settings()
      if (typeof values.recipients === 'string') {
        values = { ...values, recipients: values.recipients.split(/[,\n\r]+/).map((entry) => entry.trim()).filter(Boolean).join(',') }
      }
      // 提交当前页面字段，并保留其他页面最近保存的值。
      const updated = await api.saveSettings({ ...latest, ...values })
      setSettings(updated)
      form.setFieldsValue(updated)
      void message.success('配置已保存')
    } catch (error) {
      void message.error(errorText(error))
    } finally {
      setBusy(false)
    }
  }

  const testModel = async () => {
    setTesting(true)
    try {
      const result = await api.modelTest()
      void message.success(result.message)
    } catch (error) {
      void message.error(errorText(error))
    } finally {
      setTesting(false)
    }
  }

  if (failure) return <Alert type="error" showIcon message={failure} action={<Button onClick={() => { setFailure(''); setReload(reload + 1) }}>重试</Button>} />
  if (!settings) return <Spin />

  return <Card className="settings-card">
    <Form form={form} layout="vertical" initialValues={settings} onFinish={save}>
      {page === 'subscription' && <>
        <Form.Item label="关键词" name="keyword" rules={[{ required: true, whitespace: true, message: '请输入关键词' }]}><Input /></Form.Item>
        <Form.Item label="回看天数" name="days" rules={[{ type: 'integer', required: true, min: 1, max: 30, message: '请输入 1～30 天' }]}><InputNumber min={1} max={30} precision={0} controls={false} /></Form.Item>
        <Form.Item label="启用每日调度" name="schedule_enabled" valuePropName="checked"><Switch /></Form.Item>
        <Form.Item label="调度时间（北京时间）" name="schedule_time" rules={[{ required: true, pattern: /^(?:[01]\d|2[0-3]):[0-5]\d$/, message: '请输入 24 小时制时间' }]}><Input type="time" /></Form.Item>
      </>}
      {page === 'source' && <>
        <Form.Item label="ESPIC 来源地址"><Input value={settings.source_url} readOnly /></Form.Item>
        <Form.Item label="请求间隔（毫秒）" name="interval_ms" rules={[{ type: 'integer', required: true, min: 1000, max: 120000, message: '请输入 1000～120000 毫秒' }]}><InputNumber min={1000} max={120000} precision={0} controls={false} /></Form.Item>
        <Form.Item label="请求超时（秒）" name="timeout_seconds" rules={[{ type: 'integer', required: true, min: 5, max: 180, message: '请输入 5～180 秒' }]}><InputNumber min={5} max={180} precision={0} controls={false} /></Form.Item>
        <Alert type={settings.live_enabled ? 'success' : 'warning'} showIcon message={settings.live_enabled ? '正式采集已启用' : '正式采集未启用，正式任务将标记为受阻。'} description="管理员可通过 ESPIC_ENABLED 管理正式采集。" />
      </>}
      {page === 'model' && <>
        <Form.Item label="启用智谱模型" name="model_enabled" valuePropName="checked"><Switch /></Form.Item>
        <Form.Item label="模型名" name="model"><Input /></Form.Item>
        <Form.Item label="智谱接口地址" name="base_url"><Input readOnly /></Form.Item>
        <p>环境变量 <code>ZHIPU_API_KEY</code> <Tag color={settings.key_configured ? 'success' : 'default'}>{settings.key_configured ? '已配置' : '待配置'}</Tag></p>
      </>}
      {page === 'mail' && <>
        <Form.Item label="SMTP 主机" name="smtp_host"><Input /></Form.Item>
        <Form.Item label="SMTP 端口" name="smtp_port" rules={[{ type: 'integer', required: true, min: 1, max: 65535, message: '请输入 1～65535 的端口' }]}><InputNumber min={1} max={65535} precision={0} controls={false} /></Form.Item>
        <Form.Item label="SMTP 用户名" name="smtp_user"><Input /></Form.Item>
        <Form.Item label="发件人" name="from"><Input /></Form.Item>
        <Form.Item label="收件人" name="recipients"><Input.TextArea rows={3} placeholder="每行一个地址，也可用逗号分隔" /></Form.Item>
        <p>环境变量 <code>SMTP_PASSWORD</code> <Tag color={settings.smtp_configured ? 'success' : 'default'}>{settings.smtp_configured ? '已配置' : '待配置'}</Tag></p>
        <Alert type="info" showIcon message="在报表页可执行本地模拟投递。" />
      </>}
      <Space className="settings-actions">
        <Button type="primary" htmlType="submit" loading={busy}>保存设置</Button>
        {page === 'model' && <Button onClick={testModel} loading={testing} disabled={!settings.key_configured}>测试已保存的配置</Button>}
      </Space>
    </Form>
  </Card>
}
