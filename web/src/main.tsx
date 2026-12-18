// Ant Design 5 的命令式组件通过官方补丁接入 React 19。
import '@ant-design/v5-patch-for-react-19'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App as AntApp, ConfigProvider } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import 'antd/dist/reset.css'
import { Workbench } from './workbench'
import './style.css'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ConfigProvider locale={zhCN} theme={{ token: { colorPrimary: '#086955', colorPrimaryBg: '#e6f5ee', colorLink: '#086955', colorText: '#172e35', borderRadius: 8, fontFamily: 'Inter, Microsoft YaHei UI, sans-serif' } }}>
      <AntApp><Workbench /></AntApp>
    </ConfigProvider>
  </StrictMode>,
)
