import { useEffect, useRef, useState } from 'react';
import { Form, Input, Modal } from 'antd';
import type { Device } from '../domain';

export type DeviceEditValues = { remark?: string; memo?: string; group?: string };
export default function DeviceEditModal({ device, onSave, onCancel }: {
  device: Device | null; onSave: (values: DeviceEditValues) => Promise<unknown>; onCancel: () => void;
}) {
  const [form] = Form.useForm();
  const [pending, setPending] = useState(false);
  const submitting = useRef(false);
  useEffect(() => { if (device) form.setFieldsValue(device); }, [device, form]);
  const submit = async (values: DeviceEditValues) => {
    if (submitting.current) return;
    submitting.current = true; setPending(true);
    try { await onSave(values); } finally { submitting.current = false; setPending(false); }
  };
  return <Modal title="编辑设备信息" open={!!device} onCancel={onCancel} okText="保存修改" cancelText="取消" confirmLoading={pending} onOk={() => form.submit()}>
    <Form form={form} layout="vertical" onFinish={values => void submit(values)} disabled={pending}>
      <Form.Item name="remark" label="备注" rules={[{ max: 40, message: '备注最多 40 个字符' }]}><Input maxLength={40} showCount/></Form.Item>
      <Form.Item name="memo" label="备忘"><Input.TextArea rows={3} maxLength={200} showCount/></Form.Item>
      <Form.Item name="group" label="分组" rules={[{ required: true, whitespace: true, message: '请输入分组名称' }, { max: 20, message: '分组最多 20 个字符' }]}><Input maxLength={20}/></Form.Item>
      <p className="local-note">修改将保存至 PostgreSQL，并由服务器验证当前账号对设备的操作权限。</p>
    </Form>
  </Modal>;
}
