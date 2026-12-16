/**
 * 隧道客户端管理页面级 Hook
 * - 组合 useTunnelClientService（纯业务逻辑）
 * - 处理新增对话框、工具栏、右键菜单等页面交互
 */

import { useAppMessage } from '@/composables/useAppMessage'
import { consumeTextFileField, filesFromTextContent } from '@/utils/uploadFile'
import type { Ref } from 'vue'
import { ref } from 'vue'
import type { TunnelClient } from '../types'
import { useTunnelClientService } from './service'

function hydrateTlsUploadFields(client: TunnelClient): TunnelClient & Record<string, any> {
  const formData: any = { ...client }
  formData.tlsCaFileList = filesFromTextContent(
    client.tlsCaFile || 'ca.pem',
    client.tlsCaContent || '',
  )
  return formData
}

/**
 * 隧道客户端管理页面级 Hook
 * @param gridRef Grid 组件引用（可选）
 * @param searchFormRef 搜索表单引用（可选）
 */
export function useTunnelClientPage(gridRef?: Ref<any> | any, searchFormRef?: Ref<any> | any) {
  const message = useAppMessage()

  // 业务服务（包含 model、增删改查等）
  const service = useTunnelClientService(searchFormRef)

  // 表单对话框状态（新增/编辑/查看共用）
  const formDialogVisible = ref(false)
  const formDialogMode = ref<'create' | 'edit' | 'view'>('create')
  const currentEditClient = ref<(TunnelClient & Record<string, any>) | null>(null)

  // ============= 搜索和分页 =============

  /**
   * 处理搜索
   */
  const handleSearch = async (searchParams?: Record<string, any>) => {
    service.model.resetPagination()
    await service.loadClientList(searchParams)
  }

  /**
   * 处理分页变化
   */
  const handlePageChange = async ({
    currentPage,
    pageSize,
  }: {
    currentPage: number
    pageSize: number
  }) => {
    service.model.updatePagination({ pageIndex: currentPage, pageSize })
    await service.loadClientList()
  }

  // ============= 工具栏按钮处理 =============

  /**
   * 处理工具栏按钮点击
   * @param key 按钮 key
   * @param formData 表单数据（可选，search 操作时会传递）
   */
  const handleToolbarClick = async (key: string, formData?: Record<string, any>) => {
    switch (key) {
      case 'add':
        openAddDialog()
        break

      case 'edit': {
        // 编辑：优先勾选行，无勾选时回退到当前高亮行
        if (!gridRef?.value) {
          message.warning('Grid 引用未设置')
          return
        }
        const selectedRow = gridRef.value.getActiveRow?.()
        if (!selectedRow) {
          message.warning('请先选择或点击要编辑的客户端')
          return
        }
        await openEditDialog(selectedRow as TunnelClient)
        break
      }

      case 'connect': {
        // 连接：优先勾选行，无勾选时回退到当前高亮行
        if (!gridRef?.value) {
          message.warning('Grid 引用未设置')
          return
        }
        const selectedRow = gridRef.value.getActiveRow?.()
        if (!selectedRow) {
          message.warning('请先选择或点击要连接的客户端')
          return
        }
        await handleConnect(selectedRow as TunnelClient)
        break
      }

      case 'disconnect': {
        // 断开：优先勾选行，无勾选时回退到当前高亮行
        if (!gridRef?.value) {
          message.warning('Grid 引用未设置')
          return
        }
        const selectedRow = gridRef.value.getActiveRow?.()
        if (!selectedRow) {
          message.warning('请先选择或点击要断开的客户端')
          return
        }
        await handleDisconnect(selectedRow as TunnelClient)
        break
      }

      case 'delete': {
        // 删除：优先勾选行，无勾选时回退到当前高亮行
        if (!gridRef?.value) {
          message.warning('Grid 引用未设置')
          return
        }
        const selectedRow = gridRef.value.getActiveRow?.()
        if (!selectedRow) {
          message.warning('请先选择或点击要删除的客户端')
          return
        }
        await handleDelete(selectedRow as TunnelClient)
        break
      }

      case 'search': {
        // 如果传递了表单数据，直接使用它进行查询
        await handleSearch(formData)
        break
      }

      default:
        break
    }
  }

  // ============= 对话框处理 =============

  /**
   * 打开新增对话框
   */
  const openAddDialog = () => {
    formDialogMode.value = 'create'
    currentEditClient.value = null
    formDialogVisible.value = true
  }

  /**
   * 打开编辑对话框
   */
  const openEditDialog = async (client: TunnelClient) => {
    if (!client.tunnelClientId) {
      message.warning('客户端ID不能为空')
      return
    }

    try {
      const latestClient = await service.getClientDetail(client.tunnelClientId)
      formDialogMode.value = 'edit'
      currentEditClient.value = hydrateTlsUploadFields(latestClient || client)
      formDialogVisible.value = true
    } catch (error) {
      formDialogMode.value = 'edit'
      currentEditClient.value = hydrateTlsUploadFields(client)
      formDialogVisible.value = true
    }
  }

  /**
   * 打开查看对话框
   */
  const openViewDialog = async (client: TunnelClient) => {
    if (!client.tunnelClientId) {
      message.warning('客户端ID不能为空')
      return
    }

    try {
      const latestClient = await service.getClientDetail(client.tunnelClientId)
      formDialogMode.value = 'view'
      currentEditClient.value = hydrateTlsUploadFields(latestClient || client)
      formDialogVisible.value = true
    } catch (error) {
      formDialogMode.value = 'view'
      currentEditClient.value = hydrateTlsUploadFields(client)
      formDialogVisible.value = true
    }
  }

  /**
   * 关闭表单对话框
   */
  const closeFormDialog = () => {
    formDialogVisible.value = false
    currentEditClient.value = null
  }

  /**
   * 处理表单提交
   */
  const handleFormSubmit = async (formData?: Record<string, any>) => {
    if (!formData) return

    // 查看模式下不执行提交
    if (formDialogMode.value === 'view') {
      closeFormDialog()
      return
    }

    try {
      const processedData = { ...formData }
      const editFallback = formDialogMode.value === 'edit' ? currentEditClient.value : null

      await consumeTextFileField(processedData, 'tlsCaFileList', 'tlsCaContent', 'tlsCaFile', {
        fallbackPath: editFallback?.tlsCaFile || undefined,
      })

      if (processedData.tlsCaContent == null && editFallback?.tlsCaContent != null) {
        processedData.tlsCaContent = editFallback.tlsCaContent
      }

      const submitData: Partial<TunnelClient> = {
        tunnelClientId: processedData.tunnelClientId,
        clientName: processedData.clientName,
        clientDescription: processedData.clientDescription,
        serverAddress: processedData.serverAddress,
        serverPort: processedData.serverPort,
        authToken: processedData.authToken,
        tlsEnable: processedData.tlsEnable,
        tlsCaFile: processedData.tlsCaFile || null,
        tlsCaContent: processedData.tlsCaContent || null,
        autoReconnect: processedData.autoReconnect,
        maxRetries: processedData.maxRetries,
        retryInterval: processedData.retryInterval,
        heartbeatInterval: processedData.heartbeatInterval,
        heartbeatTimeout: processedData.heartbeatTimeout,
        activeFlag: processedData.activeFlag,
        noteText: processedData.noteText,
      }

      let success = false
      if (formDialogMode.value === 'create') {
        success = await service.addClient(submitData)
      } else if (formDialogMode.value === 'edit' && currentEditClient.value) {
        success = await service.editClient(currentEditClient.value.tunnelClientId, submitData)
      }

      if (success) {
        closeFormDialog()
      }
    } catch (error: any) {
      message.error(error.message || '提交失败，请重试')
    }
  }

  // ============= 右键菜单处理 =============

  /**
   * 处理右键菜单点击
   */
  const handleMenuClick = async ({ key, row }: { key: string; row?: TunnelClient }) => {
    if (!row) return
    switch (key) {
      case 'view':
        await openViewDialog(row)
        break
      case 'edit':
        await openEditDialog(row)
        break
      case 'connect':
        await handleConnect(row)
        break
      case 'disconnect':
        await handleDisconnect(row)
        break
      case 'delete':
        await handleDelete(row)
        break
      default:
        break
    }
  }

  // ============= 单个操作处理 =============

  /**
   * 处理连接
   */
  const handleConnect = async (client: TunnelClient) => {
    await service.connectClient(client.tunnelClientId)
  }

  /**
   * 处理断开连接
   */
  const handleDisconnect = async (client: TunnelClient) => {
    await service.disconnectClient(client.tunnelClientId)
  }

  /**
   * 处理删除
   */
  const handleDelete = async (client: TunnelClient) => {
    await service.deleteClient(client.tunnelClientId)
  }

  return {
    // 服务
    service,

    // 表单对话框状态
    formDialogVisible,
    formDialogMode,
    currentEditClient,

    // 方法
    handleSearch,
    handlePageChange,
    handleToolbarClick,
    handleMenuClick,
    openAddDialog,
    openEditDialog,
    openViewDialog,
    closeFormDialog,
    handleFormSubmit,
    handleConnect,
    handleDisconnect,
    handleDelete,
  }
}

/**
 * 隧道客户端管理 Page 类型
 */
export type TunnelClientPage = ReturnType<typeof useTunnelClientPage>
