"""Show paired field-on and field-off win rates on the calibration draw."""
from pathlib import Path
import csv
def show(path):
    print(path.parent.name, 'win % (no field), proc games %')
    rows=list(csv.DictReader(path.open()))
    for hero in sorted(set(x['A'] for x in rows)-{'0'}):
        line=[]
        for tier in ('bare','mid','high'):
            d={x['mode']:x for x in rows if x['A']==hero and x['B']=='0' and x['tierA']==tier}
            row=d['rotate']
            line.append('%s %.1f (%.1f) %.1f'%(tier,float(row['winPctA']),float(d['noField']['winPctA']),100*int(row['procGamesA'])/int(row['games'])))
        print(hero,'    '.join(line))
if __name__=='__main__':
    for file in sorted((Path(__file__).resolve().parent / 'results').glob('*-probe/duel.csv')):
        show(file)
