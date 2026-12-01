import type { CompanyMember } from '@/api/organization/departments'
import type { TenantMember } from '@/api/tenant/members'

/** 部门管理员只能看到当前部门的活跃成员，岗位字段原样带入行内编辑。 */
export function departmentMembersToCompanyMembers(
  members: TenantMember[],
  tenantId: number,
  departmentName: string,
): CompanyMember[] {
  return members
    .filter((member) => member.status === 'active')
    .map((member) => ({
      user_id: member.user_id,
      username: member.username,
      email: member.email,
      role: member.role,
      department_id: tenantId,
      department_name: departmentName,
      job_title: member.job_title,
      job_category: member.job_category,
      seat_index: member.seat_index,
    }))
}
