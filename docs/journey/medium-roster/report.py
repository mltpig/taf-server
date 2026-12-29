"""Build the human-readable MR8 measurement tables from verified Go CSVs."""
from pathlib import Path
import csv
import sys

HERE = Path(__file__).resolve().parent
DATA = HERE / 'results' / 'MR8'
names = dict(zip(['0']+[str(i) for i in range(10034,10040)], ['无师','江听澜','凤离歌','夜无眠','苏长生','楚惊雷','洛九幽']))
tiers = {'bare':'一星裸装','mid':'三星灵玉四件 +4','high':'六星神玉六件 +9'}
lines = []


def rows(path):
    with path.open() as f:
        return list(csv.DictReader(f))


def select(rs, **values):
    return [x for x in rs if all(x[k]==v for k,v in values.items())]


def total(rs, column='games'):
    return sum(int(x[column]) for x in rs)


def rate(rs, key='winsA', denom='games'):
    pct = 100 * total(rs,key) / total(rs,denom)
    return f'{pct:.5f}%' if 0 < pct < 0.005 else f'{pct:.2f}%'


def span(rs, key, scale=1):
    values = [int(x[key]) for x in rs]
    def point(n):
        return str(n) if scale==1 else f'{n/scale:.3f}'
    lo,hi = min(values),max(values)
    return point(lo) if lo==hi else point(lo)+'–'+point(hi)


def table(header, body):
    lines.extend(['| '+' | '.join(header)+' |', '|:---|'+'---:|'*(len(header)-1)])
    for row in body:
        assert len(row)==len(header)
        lines.append('| '+' | '.join(map(str,row))+' |')
    lines.append('')


def note(s):
    lines.extend([s,''])


D,S,H,B = [rows(DATA/(k+'.csv')) for k in ('duel','story','hunt','budget')]
assert len(D)==328 and len(B)==284 and total(D)==total(D,'sideChecks')
note('# MR8 复验读数')
note('[复现与试验边界](../medium-roster.md) · [论剑](results/MR8/duel.csv) · [群攻](results/MR8/budget.csv) · [山海](results/MR8/story.csv) · [深渊](results/MR8/hunt.csv) · [九尾狐换位](results/MR8/fox.csv)')
note('## 对局数和上限')
table(['样本','统计局','进入第 20 轮','上限裁决','上限裁决率'], [[title,f'{total(g):,}',total(g,k),total(g,'limit'),rate(g,'limit')] for title,g,k in [('论剑含各项对照',D,'round20'),('山海含旧令对照',S,'r20'),('深渊含固定队与复刷',H,'r20')]])
note('论剑每局另做一次物理换边，验证后不重复计数。表中不计人造耐久靶、定向反例、山海失败后的站位搜索及九尾狐专项。深渊十连组剔除首胜及之前的挑战。')
note('## 论剑对无师')
note('按原星玉结算，跨队同速段轮换优先席。甲、乙分别用 PCG(2055833,61517)、PCG(709423,11593)。每格每批 1152 对底队 × 4 排列，合计 9216 局。禁阵仍保留该通灵师、其被动、群攻和苏普攻。先手率指首轮优先席胜率。开阵和受益以全部该格对局为分母。行动号按双方合计，仅在开阵局取中位数，范围表示两批中位数。')
for k,title in tiers.items():
    note('### '+title)
    data=[]
    for a,name in names.items():
        on=select(D,mode='rotate',A=a,B='0',tierA=k)
        off=select(D,mode='noField',A=a,B='0',tierA=k)
        assert len(on)==2
        data.append([name,rate(on[:1]),rate(on[1:]),rate(on),rate(off) if off else '—',rate(on,'priorityWins'),rate(on,'openA'),rate(on,'r3A'),span(on,'openActionP50A') if off else '—',rate(on,'procGamesA'),rate(on,'castA')])
    table(['己方','甲胜','乙胜','合并胜','禁阵胜','先手率','开阵','第 3 轮开','第几招','阵内受益','本人绝招'],data)
note('## 六阵互打')
note('行对列胜率，按两批合并。每格 9216 局。对角线是同名通灵师、底队各异。两方向共用同一对照的两方结果，平局两方均不记胜。')
for k,title in tiers.items():
    note('### '+title)
    matrix=[]
    for a in names:
        row=[names[a]]
        for b in names:
            group=select(D,mode='rotate',A=max(a,b),B=min(a,b),tierA=k)
            assert len(group)==2
            row.append(rate(group,'winsA' if a>=b else 'winsB'))
        matrix.append(row)
    table(['胜率']+list(names.values()),matrix)
note('## 同速段与练度差')
note('前四列是首轮优先席胜率。随机同阵合并三档。完全镜像固定高练、相同五人、阵位、守护灵与魂玉。第六、七列比较同名阵高练对中练。末列为双方高练、折算后该阵对无师。折算只用于这两项独立对照。')
data=[]
def same(mode,a):
    return [x for x in D if x['mode']==mode and x['A']==x['B'] and (a is None or x['A']==a)]
for a,title in [*names.items(),(None,'合并')]:
    gap=select(D,mode='normalized',**({'A':a} if a is not None else {}))
    data.append([title]+[rate(same(mode,a),'priorityWins') for mode in ('legacy','rotate','mirrorLegacy','mirror')]+[rate(same(mode,a)) for mode in ('gap','normalizedGap')]+[rate(gap)])
table(['阵容','原同速','轮换','原镜像','轮换镜像','原高对中','折算高对中','折算对无师'],data)
for mode,label in [('legacy','原规则'),('rotate','轮换')]:
    g=same(mode,None)
    note(f'{label}下，开场至少有两个跨队同速段时，优先席胜率为 {rate(g,"multiPriorityWins","multiTies")}。只改首轮优先席，{total(g,"priorityFlips"):,} / {total(g)//2:,} 组胜负结果改变。')
note('## 群攻预算')
note('中性靶无防御被动，只有主目标触发装备。满练仅给施法者升星穿玉，末两列为整招直击与装备追加之和，不含阵内附伤。')
data=[]
for a in list(names)[1:]:
    def amount(case,n,key='total'):
        return select(B,id=a,case=case,targets=str(n))[0][key]
    data.append([names[a]]+[amount('bare',n) for n in (1,3,5)]+[amount('bare',5,'primary'),amount('bare',5,'secondary'),amount('duelFrost',5),amount('hardEcho',5)])
table(['通灵师','一敌','三敌','五敌','五敌主击','四名副目标','论剑凝霜五敌','困难归魂五敌'],data)
note('## 山海撤令')
note('每项固定同队独立打 50 阵。括号内为首次失败后可一步换位翻盘的额外关数，只有普通与高练凝霜执行搜索。另列四批各 12 队的普通胜率和末批高练两套。旧令默认队胜 '+str(total(select(S,gear='legacy'),'wins'))+' / 50。')
data=[]
for a,name in names.items():
    row=[name]
    for k in ('normal','midFrost','midAsura','highFrost','highAsura'):
        g=select(S,sample='fixed',id=a,gear=k)
        assert len(g)==50
        row.append(str(total(g,'wins'))+(f" (+{sum(int(x['winningEdits'])>0 for x in g)})" if k in ('normal','highFrost') else ''))
    for seed,k in [('47511','normal'),('89027','normal'),('318707','normal'),('3202447','normal'),('3202447','highFrost'),('3202447','highAsura')]:
        row.append(rate(select(S,id=a,sample=seed,gear=k),'wins'))
    data.append(row)
table(['阵容','普通','中凝霜','中修罗','高凝霜','高修罗','普通一','普通二','普通三','普通留出','高凝霜留出','高修罗留出'],data)
note('## 深渊首领')
note('报告时间为 Go 战报时长，复刷是仅压缩出招窗口的估算，单位秒。分位数按各区、层、批、阵容独立计算，表内列最小至最大，未把各行分位数平均。')
def timing(label,g):
    return [label,str(total(g,'wins'))+' / '+str(total(g)),rate(g,'wins'),rate(g,'opened'),rate(g,'effective'),span(g,'fullP50',1000),span(g,'repeatP50',1000),span(g,'repeatWinP50',1000),span(g,'repeatWinP90',1000)]
random=[x for x in H if x['sample'].isdigit()]
basic=[x for x in random if x['gear'].startswith('base')]
g=[timing('推荐双优先',select(H,sample='recommended')),timing('首胜后连刷',select(H,sample='chain'))]
for gear,name in [('base0','浅渊裸装'),('base2','幽渊两件'),('base6','极渊六件'),('midFrost','中练凝霜'),('midAsura','中练修罗'),('highFrost','高练凝霜'),('highAsura','高练修罗')]:
    g.append(timing(name,select(random,gear=gear)))
table(['组别','胜 / 局','胜率','开阵','受益','报告 P50','复刷 P50','复刷胜 P50','复刷胜 P90'],g)
note('基础档随机组每名通灵师每区每层各 512 局。末列为极渊九尾狐留出组，128 局，未做站位调整。')
data=[]
for a,name in names.items():
    g=select(basic,id=a)
    data.append([name]+[rate(select(g,tier=k),'wins') for k in ('1','2','3')]+[rate(g,'opened'),rate(g,'r3'),rate(g,'effective'),rate(select(g,region='5',tier='3'),'wins'),rate(select(g,region='5',tier='3',sample='3202447'),'wins')])
table(['阵容','浅胜','幽胜','极胜','开阵','第 3 轮开','受益','九尾极','九尾极留出'],data)
note('可通过[分组明细](results/MR8/hunt.csv)复核零开阵速杀、单区胜率和失败样本。样本与分母说明见[复跑口径](modes.md)。')
F=rows(DATA/'fox.csv')
note('## 九尾狐极渊换位')
note('每行 100 队 × 两个首轮优先席，使用另留出的 PCG(681737,89707)。护卫优先原地保留或移最快者到 1 号，随后把被测人放到 9 号。无师对照移动被替换的原侠客。胜转败列提醒玩家预览后自行取舍。')
data=[]
for a,name in names.items():
    trial=select(F,id=a,group='all',holdout='true')
    raw,guard,rear=[select(trial,layout=k) for k in ('random','guard','guardRear')]
    data.append([name]+[total(x,'wins') for x in (raw,guard,rear)]+[total(rear,'rescued'),total(rear,'reversed'),total(raw,'testedDiedBeforeUlt'),total(rear,'testedDiedBeforeUlt')])
table(['阵容','原胜','归位胜','再移后排胜','败转胜','胜转败','原首大前倒下','改后首大前倒下'],data)
output=HERE/'measurements.md'
body='\n'.join(lines)
if '--save' in sys.argv:
    output.write_text(body)
elif output.read_text()!=body:
    raise SystemExit('Measurements differ. Review before --save.')
print(output)
